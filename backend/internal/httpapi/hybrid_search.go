package httpapi

import (
	"database/sql"
	"net/http"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"example.com/notes-core/backend/internal/semantic"
)

const (
	hybridCandidateLimit    = 1000
	hybridMaxCandidateLimit = 5000
	hybridRRFConstant       = 60
)

type SearchHighlight struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Kind  string `json:"kind"`
}

type HybridSearchResult struct {
	NoteID     string            `json:"noteId"`
	Title      string            `json:"title"`
	Type       string            `json:"type"`
	UpdatedAt  string            `json:"updatedAt"`
	Snippet    string            `json:"snippet"`
	Highlights []SearchHighlight `json:"highlights"`
	MatchType  string            `json:"matchType"`
	Score      float64           `json:"score"`
}

type HybridSearchResponse struct {
	Results         []HybridSearchResult `json:"results"`
	Total           int                  `json:"total"`
	SemanticStatus  string               `json:"semanticStatus"`
	SemanticMessage string               `json:"semanticMessage,omitempty"`
}

type rankedHybridResult struct {
	result       HybridSearchResult
	textRank     int
	semanticRank int
}

type semanticSearchCandidate struct {
	result   HybridSearchResult
	score    float64
	hydrated bool
}

func (s *Server) hybridSearch(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, searchPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(raw) > maxSearchQueryBytes {
		writeError(w, http.StatusBadRequest, "search_query_too_long", "Search query must be 256 bytes or fewer")
		return
	}
	parsed, err := parseSearchQuery(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_search", err.Error())
		return
	}
	if parsed.empty() {
		writePageHeaders(w, page, 0)
		writeJSON(w, http.StatusOK, HybridSearchResponse{Results: []HybridSearchResult{}, SemanticStatus: "not_applicable"})
		return
	}

	settings, err := s.loadSettings(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load search settings")
		return
	}

	semanticStatus := "not_applicable"
	semanticMessage := ""
	var queryVector []float32
	if len(parsed.Terms) > 0 {
		if s.indexer == nil {
			semanticStatus = "unavailable"
			semanticMessage = "O worker semântico não está disponível."
		} else {
			semanticStatus = "loading"
			vectors, embedErr := s.indexer.EmbedTextsContext(r.Context(), []string{strings.Join(parsed.Terms, " ")})
			if embedErr != nil {
				semanticStatus = "unavailable"
				semanticMessage = "A busca semântica não pôde ser executada; foram mantidos os resultados textuais."
			} else if len(vectors) != 1 {
				semanticStatus = "unavailable"
				semanticMessage = "O modelo não retornou um vetor válido para esta consulta; foram mantidos os resultados textuais."
			} else if _, valid := semantic.NormalizeVector(vectors[0]); !valid {
				semanticStatus = "unavailable"
				semanticMessage = "O modelo não reconheceu termos suficientes nesta consulta para a busca semântica; foram mantidos os resultados textuais."
			} else {
				queryVector = vectors[0]
				semanticStatus = "ready"
			}
		}
	}

	results, err := s.hybridSearchCandidatesWithLimit(r, parsed, settings, queryVector, semanticStatus == "ready", hybridCandidateLimitForPage(page))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not execute hybrid search")
		return
	}

	total := len(results)
	start := page.Offset
	if start > total {
		start = total
	}
	end := start + page.Limit
	if end > total {
		end = total
	}
	pageResults := results[start:end]
	if pageResults == nil {
		pageResults = []HybridSearchResult{}
	}
	writePageHeaders(w, page, int64(total))
	writeJSON(w, http.StatusOK, HybridSearchResponse{
		Results: pageResults, Total: total, SemanticStatus: semanticStatus, SemanticMessage: semanticMessage,
	})
}

// hybridSearchCandidates runs the lexical and semantic candidate paths and
// combines their rankings. queryVector is already embedded by the shared
// worker; keeping that step outside makes this full database/ranking path
// independently benchmarkable.
func (s *Server) hybridSearchCandidates(r *http.Request, parsed parsedSearchQuery, settings appSettings, queryVector []float32, semanticReady bool) ([]HybridSearchResult, error) {
	return s.hybridSearchCandidatesWithLimit(r, parsed, settings, queryVector, semanticReady, hybridCandidateLimit)
}

// hybridCandidateLimitForPage preserves the established pool for ordinary pages
// and expands it only when a caller requests deeper pagination.
func hybridCandidateLimitForPage(page pagination) int {
	required := page.Offset + page.Limit
	if required <= hybridCandidateLimit {
		return hybridCandidateLimit
	}
	limit := required + page.Limit*2
	if limit > hybridMaxCandidateLimit {
		return hybridMaxCandidateLimit
	}
	return limit
}

func (s *Server) hybridSearchCandidatesWithLimit(r *http.Request, parsed parsedSearchQuery, settings appSettings, queryVector []float32, semanticReady bool, candidateLimit int) ([]HybridSearchResult, error) {
	if candidateLimit < 1 {
		candidateLimit = hybridCandidateLimit
	}
	if candidateLimit > hybridMaxCandidateLimit {
		candidateLimit = hybridMaxCandidateLimit
	}
	spec := buildLexicalSearchQuery(parsed)

	textResults, err := s.hybridTextCandidates(r, spec, candidateLimit)
	if err != nil {
		return nil, err
	}

	semanticResults := make([]semanticSearchCandidate, 0)
	if semanticReady {
		semanticResults, err = s.hybridSemanticCandidates(r, spec.withPrefix, spec.filterClauses, spec.filterArgs, queryVector, settings.HybridSearchSemanticFloorPercent, candidateLimit)
		if err != nil {
			return nil, err
		}
	}

	merged := make(map[string]*rankedHybridResult, len(textResults)+len(semanticResults))
	for rank, item := range textResults {
		entry := &rankedHybridResult{result: item, textRank: rank + 1}
		merged[item.NoteID] = entry
	}
	for rank, candidate := range semanticResults {
		entry := merged[candidate.result.NoteID]
		if entry == nil {
			entry = &rankedHybridResult{result: candidate.result}
			merged[candidate.result.NoteID] = entry
		}
		entry.semanticRank = rank + 1
		if entry.textRank > 0 {
			entry.result.MatchType = "both"
		} else {
			entry.result.MatchType = "semantic"
			entry.result.Snippet = candidate.result.Snippet
		}
	}

	textWeight := settings.SearchTextWeight
	semanticWeight := settings.SearchSemanticWeight
	if !semanticReady {
		// An unavailable model must not suppress ordinary term search,
		// even when the saved preference strongly favors semantic ranking.
		textWeight = 100
		semanticWeight = 0
	}
	results := make([]HybridSearchResult, 0, len(merged))
	for _, entry := range merged {
		score := 0.0
		if entry.textRank > 0 {
			score += float64(textWeight) / float64(hybridRRFConstant+entry.textRank)
			if entry.semanticRank == 0 {
				entry.result.MatchType = "text"
			}
		}
		if entry.semanticRank > 0 && semanticReady {
			score += float64(semanticWeight) / float64(hybridRRFConstant+entry.semanticRank)
		}
		entry.result.Score = score
		results = append(results, entry.result)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			if strings.ToLower(results[i].Title) == strings.ToLower(results[j].Title) {
				return results[i].NoteID < results[j].NoteID
			}
			return strings.ToLower(results[i].Title) < strings.ToLower(results[j].Title)
		}
		return results[i].Score > results[j].Score
	})
	return results, nil
}

func (s *Server) hybridTextCandidates(r *http.Request, spec lexicalSearchQuery, candidateLimit int) ([]HybridSearchResult, error) {
	snippetExpr := "n.content"
	orderBy := "n.updated_at DESC, n.title COLLATE NOCASE, n.id"
	if spec.match != "" {
		snippetExpr = "snippet(notes_fts, 2, '<mark>', '</mark>', ' … ', 18)"
		orderBy = "rank, n.title COLLATE NOCASE, n.id"
	}
	rows, err := s.db.QueryContext(r.Context(), spec.withPrefix+`
		SELECT n.id, n.title, n.type, n.updated_at, `+snippetExpr+spec.from+spec.where+`
		ORDER BY `+orderBy+`
		LIMIT ?
	`, append(append([]any{}, spec.args...), candidateLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]HybridSearchResult, 0)
	for rows.Next() {
		var item HybridSearchResult
		var snippet string
		if err := rows.Scan(&item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &snippet); err != nil {
			return nil, err
		}
		if spec.match != "" {
			item.Snippet, item.Highlights = parseMarkedSearchSnippet(snippet)
		} else {
			item.Snippet = truncateSearchSnippet(semantic.ExtractNoteBody(item.Type, snippet), 220)
		}
		item.MatchType = "text"
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func (s *Server) hybridSemanticCandidates(r *http.Request, withPrefix string, filters []string, filterArgs []any, queryVector []float32, floorPercent int64, candidateLimit int) ([]semanticSearchCandidate, error) {
	dimensions := len(queryVector)
	if dimensions == 0 {
		return []semanticSearchCandidate{}, nil
	}
	clauses := append([]string{}, filters...)
	clauses = append(clauses, "e.model_id = ?", "e.dimensions = ?", "e.note_updated_at = n.updated_at")
	args := append([]any{}, filterArgs...)
	args = append(args, semantic.ActiveModelID(r.Context(), s.db), dimensions)
	rows, err := s.db.QueryContext(r.Context(), withPrefix+`
		SELECT n.id, n.title, e.vector
		FROM notes n
		JOIN note_embeddings e ON e.note_id = n.id
		WHERE `+meaningfulSemanticNoteSQL+` AND `+strings.Join(clauses, " AND ")+`
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	normalizedQuery, ok := semantic.NormalizeVector(queryVector)
	if !ok {
		return []semanticSearchCandidate{}, nil
	}

	// RawBytes avoids another database/sql copy of each BLOB. Consume the bytes
	// before rows.Next invalidates them.
	candidates := make([]semanticSearchCandidate, 0, candidateLimit)
	bestScore := 0.0
	hasBestScore := false
	for rows.Next() {
		var noteID, title, blob sql.RawBytes
		if err := rows.Scan(&noteID, &title, &blob); err != nil {
			return nil, err
		}
		score, valid := semantic.DotProductNormalizedEncoded(normalizedQuery, blob)
		if !valid {
			continue
		}
		if !hasBestScore || score > bestScore {
			bestScore = score
			hasBestScore = true
		}
		// Only retain strings for candidates that can enter the bounded heap.
		// RawBytes is valid until the next rows.Next call, so comparisons and
		// copies must happen before advancing the cursor.
		if !semanticCandidateWouldEnterTopK(score, title, noteID, candidates, candidateLimit) {
			continue
		}
		candidate := semanticSearchCandidate{
			result: HybridSearchResult{NoteID: string(noteID), Title: string(title)},
			score:  score,
		}
		pushSemanticCandidate(&candidates, candidate, candidateLimit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return candidates, nil
	}

	// The heap contains the same best-K ordering that a full sort would
	// produce, so sorting at most K items preserves the current rank semantics.
	sort.Slice(candidates, func(i, j int) bool {
		return semanticCandidateBetter(candidates[i], candidates[j])
	})
	minimum := bestScore * 0.6
	if floorPercent > 0 {
		absoluteFloor := float64(floorPercent) / 100
		if minimum < absoluteFloor {
			minimum = absoluteFloor
		}
	}
	keep := 0
	for keep < len(candidates) && candidates[keep].score >= minimum {
		keep++
	}
	candidates = candidates[:keep]
	if len(candidates) == 0 {
		return candidates, nil
	}

	return s.hydrateHybridSemanticSnippets(r, candidates, dimensions)
}

func semanticCandidateWouldEnterTopK(score float64, title, noteID []byte, candidates []semanticSearchCandidate, limit int) bool {
	if limit <= 0 {
		return false
	}
	if len(candidates) < limit {
		return true
	}
	worst := candidates[0]
	if score != worst.score {
		return score > worst.score
	}
	if titleOrder := compareFoldedTitleBytes(title, worst.result.Title); titleOrder != 0 {
		return titleOrder < 0
	}
	return compareBytesToString(noteID, worst.result.NoteID) < 0
}

func semanticCandidateBetter(left, right semanticSearchCandidate) bool {
	if left.score != right.score {
		return left.score > right.score
	}
	if titleOrder := compareFoldedTitles(left.result.Title, right.result.Title); titleOrder != 0 {
		return titleOrder < 0
	}
	return left.result.NoteID < right.result.NoteID
}

func compareFoldedTitleBytes(left []byte, right string) int {
	for len(left) > 0 && len(right) > 0 {
		leftRune, leftSize := utf8.DecodeRune(left)
		rightRune, rightSize := utf8.DecodeRuneInString(right)
		left = left[leftSize:]
		right = right[rightSize:]

		leftRune = unicode.ToLower(leftRune)
		rightRune = unicode.ToLower(rightRune)
		if leftRune < rightRune {
			return -1
		}
		if leftRune > rightRune {
			return 1
		}
	}
	switch {
	case len(left) == 0 && len(right) == 0:
		return 0
	case len(left) == 0:
		return -1
	default:
		return 1
	}
}

func compareBytesToString(left []byte, right string) int {
	limit := len(left)
	if len(right) < limit {
		limit = len(right)
	}
	for index := 0; index < limit; index++ {
		if left[index] < right[index] {
			return -1
		}
		if left[index] > right[index] {
			return 1
		}
	}
	switch {
	case len(left) < len(right):
		return -1
	case len(left) > len(right):
		return 1
	default:
		return 0
	}
}

// compareFoldedTitles compares titles using the same Unicode lowercase
// ordering without allocating a lowercased copy for every scanned note.
func compareFoldedTitles(left, right string) int {
	for len(left) > 0 && len(right) > 0 {
		leftRune, leftSize := utf8.DecodeRuneInString(left)
		rightRune, rightSize := utf8.DecodeRuneInString(right)
		left = left[leftSize:]
		right = right[rightSize:]

		leftRune = unicode.ToLower(leftRune)
		rightRune = unicode.ToLower(rightRune)
		if leftRune < rightRune {
			return -1
		}
		if leftRune > rightRune {
			return 1
		}
	}
	switch {
	case len(left) == 0 && len(right) == 0:
		return 0
	case len(left) == 0:
		return -1
	default:
		return 1
	}
}

// The heap root is the worst retained candidate, so a better item can replace
// it in O(log K) without retaining every vector match.
func pushSemanticCandidate(candidates *[]semanticSearchCandidate, candidate semanticSearchCandidate, candidateLimit int) {
	if len(*candidates) < candidateLimit {
		*candidates = append(*candidates, candidate)
		index := len(*candidates) - 1
		for index > 0 {
			parent := (index - 1) / 2
			if !semanticCandidateBetter((*candidates)[parent], (*candidates)[index]) {
				break
			}
			(*candidates)[parent], (*candidates)[index] = (*candidates)[index], (*candidates)[parent]
			index = parent
		}
		return
	}
	if !semanticCandidateBetter(candidate, (*candidates)[0]) {
		return
	}
	(*candidates)[0] = candidate
	for index := 0; ; {
		left := index*2 + 1
		if left >= len(*candidates) {
			break
		}
		worst := left
		right := left + 1
		if right < len(*candidates) && semanticCandidateBetter((*candidates)[left], (*candidates)[right]) {
			worst = right
		}
		if !semanticCandidateBetter((*candidates)[index], (*candidates)[worst]) {
			break
		}
		(*candidates)[index], (*candidates)[worst] = (*candidates)[worst], (*candidates)[index]
		index = worst
	}
}

// Fetch full note bodies only for the bounded Top-K set, not for every vector.
func (s *Server) hydrateHybridSemanticSnippets(r *http.Request, candidates []semanticSearchCandidate, dimensions int) ([]semanticSearchCandidate, error) {
	const hydrationBatchSize = 400 // Also works with SQLite builds limited to 999 bind variables.
	indices := make(map[string]int, len(candidates))
	for index := range candidates {
		indices[candidates[index].result.NoteID] = index
	}

	for start := 0; start < len(candidates); start += hydrationBatchSize {
		end := start + hydrationBatchSize
		if end > len(candidates) {
			end = len(candidates)
		}
		var placeholders strings.Builder
		args := make([]any, 0, end-start+2)
		args = append(args, semantic.ActiveModelID(r.Context(), s.db), dimensions)
		for index := start; index < end; index++ {
			if index > start {
				placeholders.WriteByte(',')
			}
			placeholders.WriteByte('?')
			args = append(args, candidates[index].result.NoteID)
		}

		rows, err := s.db.QueryContext(r.Context(), `
			SELECT n.id, n.title, n.type, n.updated_at,
			       EXISTS(SELECT 1 FROM attributes a WHERE a.note_id = n.id
			              AND (trim(a.name) <> '' OR trim(a.value) <> '')),
			       CAST(n.content AS BLOB)
			FROM notes n
			JOIN note_embeddings e ON e.note_id = n.id
			WHERE n.is_deleted = 0
			  AND e.model_id = ?
			  AND e.dimensions = ?
			  AND e.note_updated_at = n.updated_at
			  AND n.id IN (`+placeholders.String()+`)
		`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var noteID, title, noteType, updatedAt string
			var hasLabels bool
			var content sql.RawBytes
			if err := rows.Scan(&noteID, &title, &noteType, &updatedAt, &hasLabels, &content); err != nil {
				_ = rows.Close()
				return nil, err
			}
			index, ok := indices[noteID]
			if !ok {
				continue
			}
			candidate := &candidates[index]
			candidate.result.Title = title
			candidate.result.Type = noteType
			candidate.result.UpdatedAt = updatedAt
			body := semantic.ExtractNoteBody(noteType, string(content))
			if body == "" && !hasLabels {
				continue
			}
			candidate.result.Snippet = truncateSearchSnippet(body, 220)
			if candidate.result.Snippet == "" {
				candidate.result.Snippet = candidate.result.Title
			}
			candidate.result.MatchType = "semantic"
			candidate.hydrated = true
		}
		rowErr := rows.Err()
		closeErr := rows.Close()
		if rowErr != nil {
			return nil, rowErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
	}

	hydrated := candidates[:0]
	for _, candidate := range candidates {
		if candidate.hydrated {
			hydrated = append(hydrated, candidate)
		}
	}
	return hydrated, nil
}

func parseMarkedSearchSnippet(marked string) (string, []SearchHighlight) {
	const open, close = "<mark>", "</mark>"
	var builder strings.Builder
	highlights := make([]SearchHighlight, 0)
	for len(marked) > 0 {
		start := strings.Index(marked, open)
		if start < 0 {
			builder.WriteString(marked)
			break
		}
		builder.WriteString(marked[:start])
		marked = marked[start+len(open):]
		end := strings.Index(marked, close)
		if end < 0 {
			builder.WriteString(marked)
			break
		}
		before := utf8.RuneCountInString(builder.String())
		builder.WriteString(marked[:end])
		after := utf8.RuneCountInString(builder.String())
		if after > before {
			highlights = append(highlights, SearchHighlight{Start: before, End: after, Kind: "text"})
		}
		marked = marked[end+len(close):]
	}
	return builder.String(), highlights
}

func truncateSearchSnippet(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}
