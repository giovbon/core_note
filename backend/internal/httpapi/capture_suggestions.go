package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"example.com/notes-core/backend/internal/semantic"
)

const (
	captureDestinationLimit          = 3
	captureSimilarNotesLimit         = 10
	captureSuggestionTitleMax        = 500
	captureSuggestionContentMaxBytes = 4 << 20
)

type captureSuggestionRequest struct {
	Title    string          `json:"title"`
	Content  string          `json:"content"`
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
func (s *Server) captureSuggestionsForVector(ctx context.Context, queryVector []float32, exclusions ...map[string]bool) ([]CaptureDestination, []SuggestedTag, error) {
	dimensions := len(queryVector)
	if dimensions == 0 {
		return []CaptureDestination{}, []SuggestedTag{}, nil
	}
	relatedMinScorePercent, err := storedRelatedMinScorePercent(ctx, s.db)
	if err != nil {
		return nil, nil, err
	}
	relatedScoreFloorPercent, err := storedRelatedScoreFloorPercent(ctx, s.db)
	if err != nil {
		return nil, nil, err
	}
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
	`, semantic.ModelID, dimensions)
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
		if len(exclusions) > 0 && exclusions[0][candidate.NoteID] {
			continue
		}
		if !(semantic.HasMeaningfulContent(candidate.Type, content) || hasLabels) {
			continue
		}
		vector, valid := semantic.DecodeVector(blob, dimensions)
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
		minScore := relatedSimilarityCutoff(similar[0].score, relatedMinScorePercent, relatedScoreFloorPercent)
		for i, candidate := range similar {
			if candidate.score < minScore {
				similar = similar[:i]
				break
			}
		}
	}

	destinations, err := s.captureDestinations(ctx, similar, exclusions...)
	if err != nil {
		return nil, nil, err
	}
	tags, err := s.suggestTagsFromScoredNotes(ctx, "", similar, float64(relatedScoreFloorPercent)/100)
	if err != nil {
		return nil, nil, err
	}
	return destinations, tags, nil
}

type captureDestinationScore struct {
	noteID    string
	title     string
	score     float64
	scoreSum  float64
	noteCount int
}

func (entry *captureDestinationScore) add(score float64) {
	if score > entry.score {
		entry.score = score
	}
	entry.scoreSum += score
	entry.noteCount++
}

func (entry captureDestinationScore) averageScore() float64 {
	if entry.noteCount == 0 {
		return 0
	}
	return entry.scoreSum / float64(entry.noteCount)
}

// captureDestinations maps semantically similar notes to their immediate
// parent locations. A parent may be an empty container: its relevance comes
// from the similar notes stored beneath it, not from text on the container.
// Higher ancestors are only promoted when they have meaningful local content,
// avoiding generic empty ancestors such as the journal root and year nodes.
func (s *Server) captureDestinations(ctx context.Context, similar []scoredRelatedNote, exclusions ...map[string]bool) ([]CaptureDestination, error) {
	result := make([]CaptureDestination, 0, captureDestinationLimit)
	if len(similar) == 0 {
		return result, nil
	}
	args := make([]any, 0, len(similar))
	placeholders := make([]string, 0, len(similar))
	similarScore := make(map[string]float64, len(similar))
	for _, item := range similar {
		args = append(args, item.NoteID)
		placeholders = append(placeholders, "?")
		similarScore[item.NoteID] = item.score
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.child_id, p.id, p.title
		FROM branches b
		JOIN notes p ON p.id = b.parent_id AND p.is_deleted = 0
		WHERE b.parent_id IS NOT NULL AND b.child_id IN (`+strings.Join(placeholders, ",")+`)
	`, args...)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*captureDestinationScore)
	for rows.Next() {
		var childID, parentID, parentTitle string
		if err := rows.Scan(&childID, &parentID, &parentTitle); err != nil {
			rows.Close()
			return nil, err
		}
		// The parent is a filing location. It can be empty itself as long
		// as it directly contains a semantically relevant note.
		score, ok := similarScore[childID]
		if !ok {
			continue
		}
		entry := byID[parentID]
		if entry == nil {
			entry = &captureDestinationScore{noteID: parentID, title: parentTitle}
			byID[parentID] = entry
		}
		entry.add(score)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Include ancestors with a distance discount. Group by source note so
	// multiple branches cannot count the same match more than once per destination.
	for _, item := range similar {
		path, err := s.noteTitlePath(ctx, item.NoteID)
		if err != nil {
			return nil, err
		}
		if isJournalDatePath(path) {
			continue
		}
		ancestors, err := s.db.QueryContext(ctx, `
			WITH RECURSIVE ancestors(id, depth, visited) AS (
				SELECT b.parent_id, 1, '|'||b.child_id||'|'||b.parent_id||'|'
				FROM branches b JOIN notes n ON n.id=b.parent_id AND n.is_deleted=0
				WHERE b.child_id=? AND b.parent_id IS NOT NULL
				UNION ALL
				SELECT b.parent_id, a.depth+1, a.visited||b.parent_id||'|'
				FROM ancestors a JOIN branches b ON b.child_id=a.id
				JOIN notes n ON n.id=b.parent_id AND n.is_deleted=0
				WHERE b.parent_id IS NOT NULL AND a.depth<8
				  AND instr(a.visited,'|'||b.parent_id||'|')=0
			)
			SELECT a.id, n.title, n.type, n.content,
			       EXISTS(SELECT 1 FROM attributes labels WHERE labels.note_id = n.id
			              AND (trim(labels.name) <> '' OR trim(labels.value) <> '')),
			       MIN(a.depth)
			FROM ancestors a
			JOIN notes n ON n.id = a.id
			GROUP BY a.id, n.title, n.type, n.content
			HAVING MIN(a.depth) > 1
		`, item.NoteID)
		if err != nil {
			return nil, err
		}
		for ancestors.Next() {
			var id, title, noteType, content string
			var hasLabels bool
			var depth int
			if err := ancestors.Scan(&id, &title, &noteType, &content, &hasLabels, &depth); err != nil {
				ancestors.Close()
				return nil, err
			}
			if !semantic.HasMeaningfulContent(noteType, content) && !hasLabels {
				continue
			}
			entry := byID[id]
			if entry == nil {
				entry = &captureDestinationScore{noteID: id, title: title}
				byID[id] = entry
			}
			entry.add(item.score / float64(uint64(1)<<(depth-1)))
		}
		if err := ancestors.Err(); err != nil {
			ancestors.Close()
			return nil, err
		}
		ancestors.Close()
	}

	ranked := make([]captureDestinationScore, 0, len(byID))
	for _, entry := range byID {
		ranked = append(ranked, *entry)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		if ranked[i].averageScore() != ranked[j].averageScore() {
			return ranked[i].averageScore() > ranked[j].averageScore()
		}
		if ranked[i].noteCount != ranked[j].noteCount {
			return ranked[i].noteCount > ranked[j].noteCount
		}
		return strings.ToLower(ranked[i].title) < strings.ToLower(ranked[j].title)
	})

	for _, entry := range ranked {
		excluded := false
		for _, ids := range exclusions {
			if ids[entry.noteID] {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		if len(result) >= captureDestinationLimit {
			break
		}
		path, err := s.noteTitlePath(ctx, entry.noteID)
		if err != nil {
			return nil, err
		}
		// This location is the direct parent of a similar note. Its
		// relevance comes from that child even when the container is empty.
		title := entry.title
		if len(path) > 0 {
			title = path[len(path)-1]
		}
		result = append(result, CaptureDestination{
			NoteID: entry.noteID, Title: title, Path: path,
			NoteCount: entry.noteCount, Score: entry.score,
		})
	}
	return result, nil
}

// isJournalDatePath recognizes every structural level of the default
// jornal/AAAA/MM/DD hierarchy, including the root, year and month nodes.
// A topical note such as jornal/2026/12/mameluco is not considered a date path.
func isJournalDatePath(path []string) bool {
	if len(path) == 0 || !strings.EqualFold(strings.TrimSpace(path[0]), "jornal") {
		return false
	}
	if len(path) == 1 {
		return true
	}
	if !isFixedDigitPathPart(path[1], 4) {
		return false
	}
	if len(path) == 2 {
		return true
	}
	month := strings.TrimSpace(path[2])
	if !isFixedDigitPathPart(month, 2) || month < "01" || month > "12" {
		return false
	}
	if len(path) == 3 {
		return true
	}
	day := strings.TrimSpace(path[3])
	return isFixedDigitPathPart(day, 2) && day >= "01" && day <= "31"
}

func isFixedDigitPathPart(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func (s *Server) noteTitlePath(ctx context.Context, noteID string) ([]string, error) {
	var titles string
	err := s.db.QueryRowContext(ctx, `
 WITH RECURSIVE paths(note_id,parent_id,titles,visited,depth) AS (
   SELECT b.child_id,b.parent_id,n.title,'|'||b.child_id||'|',1
   FROM branches b JOIN notes n ON n.id=b.child_id
   WHERE b.child_id=? AND n.is_deleted=0
   UNION ALL
   SELECT b.child_id,b.parent_id,n.title||char(31)||p.titles,
          p.visited||b.child_id||'|',p.depth+1
   FROM paths p JOIN branches b ON b.child_id=p.parent_id
   JOIN notes n ON n.id=b.child_id
   WHERE n.is_deleted=0 AND p.depth<256 AND instr(p.visited,'|'||b.child_id||'|')=0
 )
 SELECT titles FROM paths WHERE parent_id IS NULL
 ORDER BY depth,titles LIMIT 1
 `, noteID).Scan(&titles)
	if errors.Is(err, sql.ErrNoRows) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(titles, "\x1f"), nil
}
