package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"example.com/notes-core/backend/internal/notetext"
)

const (
	jsonTreeObjectValue         = `CASE WHEN j.type = 'object' THEN j.value ELSE '{}' END`
	internalLinkObjectPredicate = `j.type = 'object' AND json_extract(` + jsonTreeObjectValue + `, '$.type') = 'internalLink'`
	internalLinkTargetIDExpr    = `json_extract(` + jsonTreeObjectValue + `, '$.attrs.noteId')`
)

// updateLinksToNote rewrites the visible text of every internalLink mark that
// points to noteID, so links stored in other documents follow title changes.
func (s *Server) updateLinksToNote(ctx context.Context, tx *sql.Tx, noteID, title string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, type, document_json FROM notes
		WHERE document_json IS NOT NULL
		AND EXISTS (
			SELECT 1 FROM json_tree(notes.document_json) j
			WHERE `+internalLinkObjectPredicate+`
			AND `+internalLinkTargetIDExpr+` = ?
		)
	`, noteID)
	if err != nil {
		return nil, err
	}

	type linkedNote struct {
		id       string
		noteType string
		document string
	}
	var candidates []linkedNote
	for rows.Next() {
		var item linkedNote
		if err := rows.Scan(&item.id, &item.noteType, &item.document); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	updatedIDs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		rewritten, changed, err := rewriteInternalLinks(json.RawMessage(candidate.document), noteID, title)
		if err != nil {
			return nil, err
		}
		if !changed {
			continue
		}
		validated, projection, err := validateAndProjectDocument(rewritten)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE notes SET content = ?, document_json = ?, search_content = ?, updated_at = ? WHERE id = ?
		`, projection, string(validated), notetext.Extract(candidate.noteType, projection), updatedAt, candidate.id); err != nil {
			return nil, err
		}
		updatedIDs = append(updatedIDs, candidate.id)
	}
	return updatedIDs, nil
}

func rewriteInternalLinks(raw json.RawMessage, noteID, title string) (json.RawMessage, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return raw, false, err
	}
	changed, err := rewriteInternalLinkNode(root, noteID, title)
	if err != nil || !changed {
		return raw, changed, err
	}
	rewritten, err := json.Marshal(root)
	if err != nil {
		return raw, false, err
	}
	return rewritten, true, nil
}

func rewriteInternalLinkNode(value any, noteID, title string) (bool, error) {
	switch node := value.(type) {
	case map[string]any:
		changed := false
		if nodeType, _ := node["type"].(string); nodeType == "text" {
			if marks, ok := node["marks"].([]any); ok && hasInternalLinkMark(marks, noteID) {
				if text, _ := node["text"].(string); text != title {
					node["text"] = title
					changed = true
				}
			}
		}
		if children, ok := node["content"].([]any); ok {
			for _, child := range children {
				childChanged, err := rewriteInternalLinkNode(child, noteID, title)
				if err != nil {
					return changed, err
				}
				if childChanged {
					changed = true
				}
			}
		}
		return changed, nil
	case []any:
		changed := false
		for _, child := range node {
			childChanged, err := rewriteInternalLinkNode(child, noteID, title)
			if err != nil {
				return changed, err
			}
			if childChanged {
				changed = true
			}
		}
		return changed, nil
	default:
		return false, nil
	}
}

func hasInternalLinkMark(marks []any, noteID string) bool {
	for _, rawMark := range marks {
		mark, ok := rawMark.(map[string]any)
		if !ok || mark["type"] != "internalLink" {
			continue
		}
		attrs, ok := mark["attrs"].(map[string]any)
		if !ok {
			continue
		}
		if id, _ := attrs["noteId"].(string); id == noteID {
			return true
		}
	}
	return false
}

// outgoingLinks returns the distinct notes referenced by internalLink marks in
// a saved rich-text document. Missing or permanently deleted targets are
// omitted so every entry in the panel can be opened.
func (s *Server) outgoingLinks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validNoteID(id) {
		writeError(w, http.StatusBadRequest, "invalid_note_id", "Invalid note ID")
		return
	}
	page, err := parsePagination(r, searchPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}

	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}

	const cte = `WITH targets(note_id) AS (
		SELECT DISTINCT ` + internalLinkTargetIDExpr + `
		FROM notes src, json_tree(src.document_json) j
		WHERE src.id = ? AND src.document_json IS NOT NULL
		  AND ` + internalLinkObjectPredicate + `
	) `
	const from = ` FROM targets t JOIN notes n ON n.id = t.note_id AND n.is_deleted = 0 `

	var total int64
	if err := s.db.QueryRowContext(r.Context(), cte+"SELECT COUNT(*)"+from, id).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count outgoing links")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), cte+`
		SELECT n.id, n.title, n.type, n.updated_at`+from+`
		WHERE t.note_id IS NOT NULL
		ORDER BY n.title COLLATE NOCASE, n.id
		LIMIT ? OFFSET ?
	`, id, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load outgoing links")
		return
	}
	defer rows.Close()
	results := make([]SearchResult, 0)
	for rows.Next() {
		var item SearchResult
		if err := rows.Scan(&item.NoteID, &item.Title, &item.Type, &item.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read outgoing links")
			return
		}
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish outgoing links")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, results)
}
