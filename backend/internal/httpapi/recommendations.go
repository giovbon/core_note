package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"

	"example.com/notes-core/backend/internal/semantic"
)

const (
	tagSuggestionLimit  = 5
	tagSourceNotesLimit = 10
	// Model2Vec/Pititinga gives weakly positive scores even to unrelated notes.
	// Compact embeddings keep real matches well above this floor while lexical
	// neighbors (for example clima/climatização) stay below it.
	relatedMinScore        = 0.3
	tagSourceMinScoreRatio = 0.6
)

// relatedSimilarityCutoff applies one configured percentage to both
// related-note recommendations and capture destinations, with an absolute floor.
func relatedSimilarityCutoff(bestScore float64, percent int64) float64 {
	cutoff := bestScore * float64(percent) / 100
	if cutoff < relatedMinScore {
		return relatedMinScore
	}
	return cutoff
}

type RelatedNote struct {
	NoteID string `json:"noteId"`
	Title  string `json:"title"`
	Type   string `json:"type"`
}

type SuggestedTag struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	NoteCount int    `json:"noteCount"`
}

type NoteRecommendations struct {
	Status        string         `json:"status"`
	RelatedNotes  []RelatedNote  `json:"relatedNotes"`
	SuggestedTags []SuggestedTag `json:"suggestedTags"`
	IndexedNotes  int            `json:"indexedNotes"`
}

type scoredRelatedNote struct {
	RelatedNote
	score float64
}

type tagKey struct {
	name  string
	value string
}

type tagScore struct {
	Name      string
	Value     string
	Score     float64
	NoteCount int
}

func (s *Server) noteRecommendations(w http.ResponseWriter, r *http.Request) {
	noteID := r.PathValue("id")
	var noteType, noteContent string
	var hasLabels bool
	err := s.db.QueryRowContext(r.Context(),
		`SELECT n.type, n.content,
		        EXISTS(SELECT 1 FROM attributes a WHERE a.note_id = n.id
		               AND (trim(a.name) <> '' OR trim(a.value) <> ''))
		 FROM notes n WHERE n.id = ? AND n.is_deleted = 0`, noteID,
	).Scan(&noteType, &noteContent, &hasLabels)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note for recommendations")
		return
	}
	settings, err := s.loadSettings(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load recommendation settings")
		return
	}
	relatedLimit := int(settings.MaxRelatedNotes)

	if !semantic.HasMeaningfulContent(noteType, noteContent) && !hasLabels {
		writeJSON(w, http.StatusOK, NoteRecommendations{
			Status: "ready", RelatedNotes: []RelatedNote{}, SuggestedTags: []SuggestedTag{},
			IndexedNotes: s.countIndexedNotes(r),
		})
		return
	}

	var targetDimensions int
	var targetBlob []byte
	err = s.db.QueryRowContext(r.Context(), `
		SELECT e.dimensions, e.vector
		FROM note_embeddings e
		JOIN notes n ON n.id = e.note_id
		WHERE e.note_id = ? AND e.model_id = ?
		  AND e.note_updated_at = n.updated_at AND n.is_deleted = 0
	`, noteID, semantic.ModelID).Scan(&targetDimensions, &targetBlob)
	if errors.Is(err, sql.ErrNoRows) {
		if s.indexer != nil {
			s.indexer.Wake()
		}
		status := "unavailable"
		if s.indexer != nil {
			status = "indexing"
			if s.indexer.LastError() != "" {
				status = "error"
			}
		}
		writeJSON(w, http.StatusOK, NoteRecommendations{
			Status: status, RelatedNotes: []RelatedNote{}, SuggestedTags: []SuggestedTag{},
			IndexedNotes: s.countIndexedNotes(r),
		})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note embedding")
		return
	}
	target, ok := semantic.DecodeVector(targetBlob, targetDimensions)
	if !ok {
		if s.indexer != nil {
			s.indexer.Wake()
		}
		status := "unavailable"
		if s.indexer != nil {
			status = "indexing"
			if s.indexer.LastError() != "" {
				status = "error"
			}
		}
		writeJSON(w, http.StatusOK, NoteRecommendations{
			Status: status, RelatedNotes: []RelatedNote{}, SuggestedTags: []SuggestedTag{},
			IndexedNotes: s.countIndexedNotes(r),
		})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `
		SELECT n.id, n.title, n.type, n.content,
		       EXISTS(SELECT 1 FROM attributes a WHERE a.note_id = n.id
		              AND (trim(a.name) <> '' OR trim(a.value) <> '')),
		       e.vector
		FROM notes n
		JOIN note_embeddings e ON e.note_id = n.id
		WHERE n.id <> ? AND n.is_deleted = 0
		  AND e.model_id = ? AND e.dimensions = ?
		  AND e.note_updated_at = n.updated_at
	`, noteID, semantic.ModelID, targetDimensions)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not compare note embeddings")
		return
	}
	scored := make([]scoredRelatedNote, 0)
	for rows.Next() {
		var candidate scoredRelatedNote
		var content string
		var hasLabels bool
		var blob []byte
		if err := rows.Scan(&candidate.NoteID, &candidate.Title, &candidate.Type, &content, &hasLabels, &blob); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read related note embeddings")
			return
		}
		if !(semantic.HasMeaningfulContent(candidate.Type, content) || hasLabels) {
			continue
		}
		vector, valid := semantic.DecodeVector(blob, targetDimensions)
		if !valid {
			continue
		}
		candidate.score = semantic.CosineSimilarity(target, vector)
		scored = append(scored, candidate)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading related note embeddings")
		return
	}
	rows.Close()

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score == scored[j].score {
			return strings.ToLower(scored[i].Title) < strings.ToLower(scored[j].Title)
		}
		return scored[i].score > scored[j].score
	})

	related := make([]RelatedNote, 0, relatedLimit)
	if len(scored) > 0 {
		minScore := relatedSimilarityCutoff(scored[0].score, settings.RelatedMinScorePercent)
		for _, candidate := range scored {
			if len(related) >= relatedLimit {
				break
			}
			if candidate.score < minScore {
				break
			}
			related = append(related, candidate.RelatedNote)
		}
	}

	suggested, err := s.suggestTagsFromRelated(r, noteID, scored)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not suggest note tags")
		return
	}
	writeJSON(w, http.StatusOK, NoteRecommendations{
		Status: "ready", RelatedNotes: related, SuggestedTags: suggested,
		IndexedNotes: s.countIndexedNotes(r),
	})
}

func sourceSimilarity(related []scoredRelatedNote, noteID string, limit int) float64 {
	if limit > len(related) {
		limit = len(related)
	}
	for _, candidate := range related[:limit] {
		if candidate.NoteID == noteID {
			return candidate.score
		}
	}
	return 0
}
func (s *Server) countIndexedNotes(r *http.Request) int {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT n.type, n.content,
		       EXISTS(SELECT 1 FROM attributes a WHERE a.note_id = n.id
		              AND (trim(a.name) <> '' OR trim(a.value) <> ''))
		FROM note_embeddings e
		JOIN notes n ON n.id = e.note_id
		WHERE n.is_deleted = 0 AND e.model_id = ?
		  AND e.dimensions > 0 AND e.note_updated_at = n.updated_at
	`, semantic.ModelID)
	if err != nil {
		return 0
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var noteType, content string
		var hasLabels bool
		if err := rows.Scan(&noteType, &content, &hasLabels); err != nil {
			return 0
		}
		if semantic.HasMeaningfulContent(noteType, content) || hasLabels {
			count++
		}
	}
	if rows.Err() != nil {
		return 0
	}
	return count
}

func (s *Server) suggestTagsFromRelated(r *http.Request, noteID string, related []scoredRelatedNote) ([]SuggestedTag, error) {
	return s.suggestTagsFromScoredNotes(r.Context(), noteID, related)
}

// suggestTagsFromScoredNotes proposes tags used by the nearest notes. When
// excludeNoteID is non-empty, tags already present on that note are omitted.
func (s *Server) suggestTagsFromScoredNotes(ctx context.Context, excludeNoteID string, related []scoredRelatedNote) ([]SuggestedTag, error) {
	sourceCount := len(related)
	if sourceCount > tagSourceNotesLimit {
		sourceCount = tagSourceNotesLimit
	}
	if sourceCount == 0 || related[0].score < relatedMinScore {
		return []SuggestedTag{}, nil
	}
	minSourceScore := related[0].score * tagSourceMinScoreRatio
	if minSourceScore < relatedMinScore {
		minSourceScore = relatedMinScore
	}

	existing := make(map[tagKey]struct{})
	if excludeNoteID != "" {
		currentRows, err := s.db.QueryContext(ctx,
			`SELECT name, value FROM attributes WHERE note_id = ?`, excludeNoteID)
		if err != nil {
			return nil, err
		}
		for currentRows.Next() {
			var name, value string
			if err := currentRows.Scan(&name, &value); err != nil {
				currentRows.Close()
				return nil, err
			}
			existing[tagKey{name: strings.ToLower(strings.TrimSpace(name)), value: strings.ToLower(strings.TrimSpace(value))}] = struct{}{}
		}
		if err := currentRows.Err(); err != nil {
			currentRows.Close()
			return nil, err
		}
		currentRows.Close()
	}

	sourceIDs := make([]string, 0, sourceCount)
	for index := 0; index < sourceCount; index++ {
		sourceIDs = append(sourceIDs, related[index].NoteID)
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(sourceIDs)), ",")
	args := make([]any, 0, len(sourceIDs))
	for _, id := range sourceIDs {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT note_id, name, value FROM attributes WHERE note_id IN (`+placeholders+`)`,
		args...)
	if err != nil {
		return nil, err
	}
	scores := make(map[tagKey]*tagScore)
	for rows.Next() {
		var sourceID, name, value string
		if err := rows.Scan(&sourceID, &name, &value); err != nil {
			rows.Close()
			return nil, err
		}
		key := tagKey{name: strings.ToLower(strings.TrimSpace(name)), value: strings.ToLower(strings.TrimSpace(value))}
		if key.name == "" {
			continue
		}
		if _, present := existing[key]; present {
			continue
		}
		// Ignore notes much less similar than the best match; their labels
		// usually belong to another subject.
		if sourceScore := sourceSimilarity(related, sourceID, sourceCount); sourceScore < minSourceScore {
			continue
		}
		entry := scores[key]
		if entry == nil {
			entry = &tagScore{Name: name, Value: value}
			scores[key] = entry
		}
		for rank, candidate := range related[:sourceCount] {
			if candidate.NoteID == sourceID {
				entry.NoteCount++
				entry.Score += candidate.score / float64(rank+1)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	ranked := make([]tagScore, 0, len(scores))
	for _, score := range scores {
		if score.NoteCount > 0 {
			ranked = append(ranked, *score)
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Score == ranked[j].Score {
			if ranked[i].NoteCount == ranked[j].NoteCount {
				return strings.ToLower(ranked[i].Name) < strings.ToLower(ranked[j].Name)
			}
			return ranked[i].NoteCount > ranked[j].NoteCount
		}
		return ranked[i].Score > ranked[j].Score
	})

	result := make([]SuggestedTag, 0, tagSuggestionLimit)
	for index, score := range ranked {
		if index >= tagSuggestionLimit {
			break
		}
		result = append(result, SuggestedTag{Name: score.Name, Value: score.Value, NoteCount: score.NoteCount})
	}
	return result, nil
}
