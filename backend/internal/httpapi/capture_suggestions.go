package httpapi

import (
	"context"
	"encoding/json"
	"math"
	"time"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"

	"example.com/notes-core/backend/internal/semantic"
)

const (
	captureDestinationLimit          = 3
	captureSimilarNotesLimit         = 10
	captureSuggestionTitleMax        = 500
	captureSuggestionContentMaxBytes = 4 << 20
)

type captureSuggestionRequest struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Document json.RawMessage `json:"document"`
}

type CaptureDestination struct {
	NoteID    string   `json:"noteId"`
	Title     string   `json:"title"`
	Path      []string `json:"path"`
	NoteCount int      `json:"noteCount"`
	Score     float64  `json:"score"`
}

type CaptureSuggestions struct {
	Status        string               `json:"status"`
	Destinations  []CaptureDestination `json:"destinations"`
	SuggestedTags []SuggestedTag       `json:"suggestedTags"`
}

// captureSuggestions ranks existing folders and tags for a page that was
// extracted in the browser but not saved yet. The page is embedded on demand
// with the same model and text layout used by background note indexing.
func (s *Server) captureSuggestions(w http.ResponseWriter, r *http.Request) {
	var req captureSuggestionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if len(req.Title) > captureSuggestionTitleMax {
		writeError(w, http.StatusBadRequest, "invalid_title", "Title is too long")
		return
	}
	if len(req.Document) > 0 {
		if req.Content != "" {
			writeError(w, http.StatusBadRequest, "ambiguous_note_content", "Send either content or document")
			return
		}
		_, projection, err := validateAndProjectDocument(req.Document)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_document", err.Error())
			return
		}
		req.Content = projection
	}
	if strings.TrimSpace(req.Content) == "" {
		writeError(w, http.StatusBadRequest, "capture_content_required", "Captured content is empty")
		return
	}
	if len(req.Content) > captureSuggestionContentMaxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "note_content_too_large", "Note content exceeds the 4 MiB limit")
		return
	}
	unavailable := CaptureSuggestions{
		Status: "unavailable", Destinations: []CaptureDestination{}, SuggestedTags: []SuggestedTag{},
	}
	if s.indexer == nil {
		writeJSON(w, http.StatusOK, unavailable)
		return
	}
	text := semantic.TextForEmbedding(req.Title, "text", req.Content, nil)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	vectors, err := s.indexer.EmbedTextsContext(ctx, []string{text})
	if err != nil || len(vectors) != 1 {
		writeJSON(w, http.StatusOK, unavailable)
		return
	}
	queryVector, ok := semantic.NormalizeVector(vectors[0])
	if !ok {
		writeJSON(w, http.StatusOK, unavailable)
		return
	}
	destinations, tags, err := s.captureSuggestionsForVector(r.Context(), queryVector)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not compute capture suggestions")
		return
	}
	writeJSON(w, http.StatusOK, CaptureSuggestions{
		Status: "ready", Destinations: destinations, SuggestedTags: tags,
	})
}

// captureSuggestionsForVector separates embedding the draft from scanning the
// stored vectors so destination ranking and tag suggestions can be tested
// deterministically without an embedding worker.
func (s *Server) captureSuggestionsForVector(ctx context.Context, queryVector []float32) ([]CaptureDestination, []SuggestedTag, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT n.id, n.title, n.type, n.content,
		       EXISTS(SELECT 1 FROM attributes a WHERE a.note_id = n.id
		              AND (trim(a.name) <> '' OR trim(a.value) <> '')),
		       e.vector
		FROM notes n
		JOIN note_embeddings e ON e.note_id = n.id
		WHERE n.is_deleted = 0
		  AND e.model_id = ? AND e.dimensions = ?
		  AND e.note_updated_at = n.updated_at
	`, semantic.ModelID, semantic.Dimensions)
	if err != nil {
		return nil, nil, err
	}
	similar := make([]scoredRelatedNote, 0, captureSimilarNotesLimit)
	for rows.Next() {
		var candidate scoredRelatedNote
		var content string
		var hasLabels bool
		var blob []byte
		if err := rows.Scan(&candidate.NoteID, &candidate.Title, &candidate.Type, &content, &hasLabels, &blob); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if !(semantic.HasMeaningfulContent(candidate.Type, content) || hasLabels) {
			continue
		}
		vector, valid := semantic.DecodeVector(blob, semantic.Dimensions)
		if !valid {
			continue
		}
		candidate.score = semantic.CosineSimilarity(queryVector, vector)
		// Insert into a bounded, sorted top-K rather than sorting all notes.
		if math.IsNaN(candidate.score) || math.IsInf(candidate.score, 0) {
			continue
		}
		i := sort.Search(len(similar), func(i int) bool {
			other := similar[i]
			if candidate.score != other.score {
				return candidate.score > other.score
			}
			a, b := strings.ToLower(candidate.Title), strings.ToLower(other.Title)
			if a != b {
				return a < b
			}
			return candidate.NoteID < other.NoteID
		})
		if i < captureSimilarNotesLimit {
			if len(similar) < captureSimilarNotesLimit {
				similar = append(similar, scoredRelatedNote{})
			}
			copy(similar[i+1:], similar[i:len(similar)-1])
			similar[i] = candidate
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()
	if len(similar) > 0 {
		minScore := similar[0].score * relatedMinScoreRatio
		if minScore < relatedMinScore {
			minScore = relatedMinScore
		}
		for i, candidate := range similar {
			if candidate.score < minScore {
				similar = similar[:i]
				break
			}
		}
	}

