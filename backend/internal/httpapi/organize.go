package httpapi

import (
	"database/sql"
	"errors"
	"net/http"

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
	var dimensions int
	var blob []byte
	err = s.db.QueryRowContext(r.Context(), `
		SELECT e.dimensions, e.vector FROM note_embeddings e
		JOIN notes n ON n.id = e.note_id
		WHERE e.note_id = ? AND e.model_id = ? AND e.note_updated_at = n.updated_at
	`, noteID, semantic.ModelID).Scan(&dimensions, &blob)
	if errors.Is(err, sql.ErrNoRows) {
		if s.indexer != nil {
			s.indexer.Wake()
			empty.Status = "indexing"
		}
		writeJSON(w, http.StatusOK, empty)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note embedding")
		return
	}
	vector, ok := semantic.DecodeVector(blob, dimensions)
	if !ok {
		writeJSON(w, http.StatusOK, empty)
		return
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
