package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"example.com/notes-core/backend/internal/semantic"
)

// organizeSuggestions reuses the capture ranking with the note's stored vector.
// Exclude the source, its descendants and its current parent before ranking.
func (s *Server) organizeSuggestions(w http.ResponseWriter, r *http.Request) {
	var noteID string
	var parentID sql.NullString
	err := s.db.QueryRowContext(r.Context(), `
		SELECT b.child_id, b.parent_id FROM branches b
		JOIN notes n ON n.id = b.child_id AND n.is_deleted = 0
		WHERE b.id = ?`, r.PathValue("id")).Scan(&noteID, &parentID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "branch_not_found", "Branch not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load branch")
		return
	}
	empty := CaptureSuggestions{Status: "unavailable", Destinations: []CaptureDestination{}, SuggestedTags: []SuggestedTag{}}
	var noteTitle, noteType, noteContent string
	err = s.db.QueryRowContext(r.Context(), `
		SELECT title, type, content FROM notes WHERE id = ? AND is_deleted = 0
	`, noteID).Scan(&noteTitle, &noteType, &noteContent)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note content")
		return
	}
	attributes := make([]semantic.NoteAttribute, 0)
	attributeRows, err := s.db.QueryContext(r.Context(), `
		SELECT name, value FROM attributes WHERE note_id = ? ORDER BY name, value
	`, noteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note tags")
		return
	}
	for attributeRows.Next() {
		var attribute semantic.NoteAttribute
		if err := attributeRows.Scan(&attribute.Name, &attribute.Value); err != nil {
			attributeRows.Close()
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read note tags")
			return
		}
		attributes = append(attributes, attribute)
	}
	if err := attributeRows.Err(); err != nil {
		attributeRows.Close()
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading note tags")
		return
	}
	attributeRows.Close()

	// An empty note has no semantic content to compare. Tell the UI explicitly
	// instead of presenting a generic embedding error.
	if !semantic.HasMeaningfulContent(noteType, noteContent, attributes) {
		empty.Status = "empty"
		writeJSON(w, http.StatusOK, empty)
		return
	}

	var dimensions int
	var blob []byte
	err = s.db.QueryRowContext(r.Context(), `
		SELECT e.dimensions, e.vector FROM note_embeddings e
		JOIN notes n ON n.id = e.note_id
		WHERE e.note_id = ? AND e.model_id = ? AND e.note_updated_at = n.updated_at
	`, noteID, semantic.ActiveModelID(r.Context(), s.db)).Scan(&dimensions, &blob)
	var vector []float32
	if err == nil {
		vector, _ = semantic.DecodeVector(blob, dimensions)
	} else if !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note embedding")
		return
	}
	// Notes that have not finished background indexing can still be organized.
	// Reuse the same worker and embedding projection without persisting a second
	// copy; the indexer will store the canonical embedding in its normal cycle.
	if len(vector) == 0 {
		if s.indexer == nil {
			writeJSON(w, http.StatusOK, empty)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		text := semantic.TextForEmbedding(noteTitle, noteType, noteContent, attributes)
		vectors, embedErr := s.indexer.EmbedTextsContext(ctx, []string{text})
		if embedErr != nil || len(vectors) != 1 {
			writeJSON(w, http.StatusOK, empty)
			return
		}
		vector, _ = semantic.NormalizeVector(vectors[0])
		if len(vector) == 0 {
			writeJSON(w, http.StatusOK, empty)
			return
		}
	}
	rows, err := s.db.QueryContext(r.Context(), `
		WITH RECURSIVE subtree(id) AS (
			SELECT ? UNION
			SELECT b.child_id FROM branches b JOIN subtree t ON b.parent_id = t.id
		) SELECT id FROM subtree`, noteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note subtree")
		return
	}
	excluded := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read note subtree")
			return
		}
		excluded[id] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading note subtree")
		return
	}
	// Current parent is not a useful destination, but its other children
	// can still provide evidence for other destinations.
	destinationExclusions := make(map[string]bool, len(excluded)+1)
	for id := range excluded {
		destinationExclusions[id] = true
	}
	if parentID.Valid {
		destinationExclusions[parentID.String] = true
	}
	destinations, _, err := s.captureSuggestionsForVector(r.Context(), vector, excluded, destinationExclusions)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not compute organization suggestions")
		return
	}
	writeJSON(w, http.StatusOK, CaptureSuggestions{Status: "ready", Destinations: destinations, SuggestedTags: []SuggestedTag{}})
}
