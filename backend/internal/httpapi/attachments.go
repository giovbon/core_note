package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

const (
	maxAttachmentBytes        int64 = defaultAttachmentMiB << 20
	attachmentMultipartMemory       = 1 << 20
)

type Attachment struct {
	ID        string  `json:"id"`
	NoteID    string  `json:"noteId"`
	ParentID  *string `json:"parentId"`
	SHA256    string  `json:"sha256"`
	FileName  string  `json:"fileName"`
	MediaType string  `json:"mediaType"`
	Size      int64   `json:"size"`
	CreatedAt string  `json:"createdAt"`
	Position  int64   `json:"-"`
}

func (s *Server) listAttachments(w http.ResponseWriter, r *http.Request) {
	noteID := r.PathValue("id")
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}
	s.listAttachmentsForParent(w, r, &noteID)
}

// listAttachmentsByParent lists the attachments placed directly under a note
// or at the notebook root when parentId is omitted/empty.
func (s *Server) listAttachmentsByParent(w http.ResponseWriter, r *http.Request) {
	parentID := strings.TrimSpace(r.URL.Query().Get("parentId"))
	var parent *string
	if parentID != "" {
		var exists int
		if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, parentID).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "note_not_found", "Parent note not found")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
			}
			return
		}
		parent = &parentID
	}
	s.listAttachmentsForParent(w, r, parent)
}

func nullableAttachmentParent(parentID *string) any {
	if parentID == nil {
		return nil
	}
	return *parentID
}

func compactAttachmentPositions(ctx context.Context, tx *sql.Tx, parentID *string, isInline int) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM note_attachments
		WHERE parent_id IS ? AND is_inline = ?
		ORDER BY position, created_at, id
	`, nullableAttachmentParent(parentID), isInline)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for position, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE note_attachments SET position = ? WHERE id = ?`, position, id); err != nil {
			return err
		}
	}
	return nil
}

func placeAttachmentAt(ctx context.Context, tx *sql.Tx, parentID *string, isInline int, movingAttachmentID string, requested *int64) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM note_attachments
		WHERE parent_id IS ? AND is_inline = ? AND id <> ?
		ORDER BY position, created_at, id
	`, nullableAttachmentParent(parentID), isInline, movingAttachmentID)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	position := int64(len(ids))
	if requested != nil {
		position = *requested
		if position > int64(len(ids)) {
			position = int64(len(ids))
		}
	}
	ordered := make([]string, 0, len(ids)+1)
	ordered = append(ordered, ids[:position]...)
	ordered = append(ordered, movingAttachmentID)
	ordered = append(ordered, ids[position:]...)
	for index, id := range ordered {
		if _, err := tx.ExecContext(ctx, `UPDATE note_attachments SET position = ? WHERE id = ?`, index, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) listAttachmentsForParent(w http.ResponseWriter, r *http.Request, parentID *string) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	var total int64
	if err := s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM note_attachments a
		JOIN notes owner ON owner.id = a.note_id AND owner.is_deleted = 0
		WHERE a.parent_id IS ? AND a.is_inline = 0
	`, nullableAttachmentParent(parentID)).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count attachments")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at, a.position
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		JOIN notes owner ON owner.id = a.note_id AND owner.is_deleted = 0
		WHERE a.parent_id IS ? AND a.is_inline = 0
		ORDER BY a.position, a.created_at, a.id
		LIMIT ? OFFSET ?
	`, nullableAttachmentParent(parentID), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachments")
		return
	}
	defer rows.Close()
	items := make([]Attachment, 0)
	for rows.Next() {
		var item Attachment
		var parent sql.NullString
		if err := rows.Scan(&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName, &item.MediaType, &item.Size, &item.CreatedAt, &item.Position); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read attachments")
			return
		}
		if parent.Valid {
			value := parent.String
			item.ParentID = &value
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading attachments")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

type moveAttachmentRequest struct {
	ParentID json.RawMessage `json:"parentId"`
	Position *int64          `json:"position"`
	FileName *string         `json:"fileName"`
}

// moveAttachment repositions and/or renames an attachment. A note target also
// transfers ownership (note_id); null places it at the notebook root while
// keeping its last owning note as origin metadata.
func (s *Server) moveAttachment(w http.ResponseWriter, r *http.Request) {
	var req moveAttachmentRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	hasParent := len(req.ParentID) > 0
	hasFileName := req.FileName != nil
	if !hasParent && !hasFileName {
		writeError(w, http.StatusBadRequest, "missing_parent", "parentId is required; use null for the root")
		return
	}
	if !hasParent && req.Position != nil {
		writeError(w, http.StatusBadRequest, "missing_parent", "parentId is required when position is provided")
		return
	}
	var newFileName string
	if hasFileName {
		name, err := safeAttachmentFileName(*req.FileName)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_filename", err.Error())
			return
		}
		newFileName = name
	}
	var newParentID *string
	if hasParent && strings.TrimSpace(string(req.ParentID)) != "null" {
		var value string
		if err := json.Unmarshal(req.ParentID, &value); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_parent", "parentId must be a string or null")
			return
		}
		if value != "" {
			newParentID = &value
		}
	}
	if req.Position != nil && *req.Position < 0 {
		writeError(w, http.StatusBadRequest, "invalid_position", "position must be zero or greater")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	attachmentID := r.PathValue("id")
	var ownerNoteID string
	var oldParent sql.NullString
	var isInline int
	if err := tx.QueryRowContext(r.Context(), `SELECT note_id, parent_id, is_inline FROM note_attachments WHERE id = ?`, attachmentID).Scan(&ownerNoteID, &oldParent, &isInline); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "attachment_not_found", "Attachment not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment")
		}
		return
	}
	if hasFileName {
		if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET file_name = ? WHERE id = ?`, newFileName, attachmentID); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not rename attachment")
			return
		}
	}
	if hasParent {
		var oldParentID *string
		if oldParent.Valid {
			value := oldParent.String
			oldParentID = &value
		}
		parentChanged := !sameNullableID(oldParentID, newParentID)

		if newParentID != nil {
			var active int
			if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, *newParentID).Scan(&active); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					writeError(w, http.StatusNotFound, "parent_not_found", "Parent note not found")
				} else {
					writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
				}
				return
			}
			if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET parent_id = ?, note_id = ? WHERE id = ?`, *newParentID, *newParentID, attachmentID); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not move attachment")
				return
			}
		} else {
			if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET parent_id = NULL WHERE id = ?`, attachmentID); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not move attachment")
				return
			}
		}
		if parentChanged {
			if err := compactAttachmentPositions(r.Context(), tx, oldParentID, isInline); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not reorder previous attachments")
				return
			}
		}
		if parentChanged || req.Position != nil {
			if err := placeAttachmentAt(r.Context(), tx, newParentID, isInline, attachmentID, req.Position); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not order attachment")
				return
			}
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attachment changes")
		return
	}

	var item Attachment
	var parent sql.NullString
	err = s.db.QueryRowContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at, a.position
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		WHERE a.id = ?
	`, attachmentID).Scan(
		&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName,
		&item.MediaType, &item.Size, &item.CreatedAt, &item.Position,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not reload moved attachment")
		return
	}
	if parent.Valid {
		value := parent.String
		item.ParentID = &value
	}
	writeJSON(w, http.StatusOK, item)
}
