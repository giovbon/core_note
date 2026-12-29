package httpapi

import (
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"example.com/notes-core/backend/internal/semantic"
)

const (
	hybridCandidateLimit = 1000
	hybridRRFConstant    = 60
	hybridSemanticFloor  = 0.2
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
	result HybridSearchResult
	score  float64
	body   string
}

type semanticToken struct {
	noteID string
	word   string
	start  int
	end    int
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
			} else {
				queryVector = vectors[0]
				semanticStatus = "ready"
			}
		}
	}

	results, err := s.hybridSearchCandidates(r, parsed, settings, queryVector, semanticStatus == "ready")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not execute hybrid search")
		return
	}

	total := len(results)
	start = page.Offset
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
	filterClauses, filterArgs := hybridSearchFilters(parsed)
	match := ftsMatchTerms(parsed.Terms)

	textResults, err := s.hybridTextCandidates(r, filterClauses, filterArgs, match)
	if err != nil {
		return nil, err
	}

	semanticResults := make([]semanticSearchCandidate, 0)
	if semanticReady {
		semanticResults, err = s.hybridSemanticCandidates(r, filterClauses, filterArgs, queryVector)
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

func hybridSearchFilters(parsed parsedSearchQuery) ([]string, []any) {
	clauses := []string{"n.is_deleted = 0"}
	args := make([]any, 0, len(parsed.Titles)+len(parsed.Labels)*2+len(parsed.ParentIDs)+len(parsed.InIDs))
	for _, title := range parsed.Titles {
		clauses = append(clauses, `LOWER(n.title) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(strings.ToLower(title))+"%")
	}
	for _, label := range parsed.Labels {
		if label.HasValue {
			clauses = append(clauses, `EXISTS (SELECT 1 FROM attributes a WHERE a.note_id = n.id AND a.kind = 'label' AND a.name = ? AND a.value = ?)`)
			args = append(args, label.Name, label.Value)
		} else {
			clauses = append(clauses, `EXISTS (SELECT 1 FROM attributes a WHERE a.note_id = n.id AND a.kind = 'label' AND a.name = ?)`)
			args = append(args, label.Name)
		}
	}
	for _, parentID := range parsed.ParentIDs {
		clauses = append(clauses, `EXISTS (SELECT 1 FROM branches b WHERE b.child_id = n.id AND b.parent_id = ?)`)
		args = append(args, parentID)
	}
	for _, inID := range parsed.InIDs {
		clauses = append(clauses, `n.id IN (WITH RECURSIVE subtree(id) AS (
			SELECT ? UNION
			SELECT b.child_id FROM branches b JOIN subtree s ON b.parent_id = s.id
		) SELECT id FROM subtree)`)
		args = append(args, inID)
	}
	return clauses, args
}

func (s *Server) hybridTextCandidates(r *http.Request, filters []string, filterArgs []any, match string) ([]HybridSearchResult, error) {
	clauses := append([]string{}, filters...)
	args := append([]any{}, filterArgs...)
	from := " FROM notes n"
	snippetExpr := "n.content"
	orderBy := "n.updated_at DESC, n.title COLLATE NOCASE, n.id"
	if match != "" {
		from = " FROM notes_fts JOIN notes n ON n.id = notes_fts.note_id"
		clauses = append(clauses, "notes_fts MATCH ?")
		args = append(args, match)
		snippetExpr = "snippet(notes_fts, 2, '<mark>', '</mark>', ' … ', 18)"
		orderBy = "rank, n.title COLLATE NOCASE, n.id"
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT n.id, n.title, n.type, n.updated_at, `+snippetExpr+from+`
		WHERE `+strings.Join(clauses, " AND ")+`
		ORDER BY `+orderBy+`
		LIMIT ?
	`, append(args, hybridCandidateLimit)...)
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
		if match != "" {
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

func (s *Server) hybridSemanticCandidates(r *http.Request, filters []string, filterArgs []any, queryVector []float32) ([]semanticSearchCandidate, error) {
	clauses := append([]string{}, filters...)
	clauses = append(clauses, "e.model_id = ?", "e.dimensions = ?", "e.note_updated_at = n.updated_at")
	args := append([]any{}, filterArgs...)
	args = append(args, semantic.ModelID, semantic.Dimensions)
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT n.id, n.title, n.type, n.updated_at, n.content,
		       EXISTS(SELECT 1 FROM attributes a WHERE a.note_id = n.id AND a.kind = 'label'
		              AND (trim(a.name) <> '' OR trim(a.value) <> '')),
		       e.vector
		FROM notes n
		JOIN note_embeddings e ON e.note_id = n.id
		WHERE `+strings.Join(clauses, " AND ")+`
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := make([]semanticSearchCandidate, 0)
	for rows.Next() {
		var candidate semanticSearchCandidate
		var content string
		var hasLabels bool
		var blob []byte
		if err := rows.Scan(&candidate.result.NoteID, &candidate.result.Title, &candidate.result.Type,
			&candidate.result.UpdatedAt, &content, &hasLabels, &blob); err != nil {
			return nil, err
		}
		body := semantic.ExtractNoteBody(candidate.result.Type, content)
		if body == "" && !hasLabels {
			continue
		}
		vector, valid := semantic.DecodeVector(blob, semantic.Dimensions)
		if !valid {
			continue
		}
		candidate.score = semantic.CosineSimilarity(queryVector, vector)
		candidate.result.Snippet = truncateSearchSnippet(body, 220)
		if candidate.result.Snippet == "" {
			candidate.result.Snippet = candidate.result.Title
		}
		candidate.result.MatchType = "semantic"
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score == candidates[j].score {
			return strings.ToLower(candidates[i].result.Title) < strings.ToLower(candidates[j].result.Title)
		}
		return candidates[i].score > candidates[j].score
	})
	if len(candidates) == 0 {
		return candidates, nil
	}
	minimum := candidates[0].score * 0.6
	if minimum < hybridSemanticFloor {
		minimum = hybridSemanticFloor
	}
	filtered := make([]semanticSearchCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.score < minimum || len(filtered) >= hybridCandidateLimit {
			break
		}
		filtered = append(filtered, candidate)
	}
	return filtered, nil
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

