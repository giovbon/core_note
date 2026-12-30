package httpapi

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"example.com/notes-core/backend/internal/semantic"
)

type hybridExperimentResultSet struct {
	Total   int                  `json:"total"`
	Results []HybridSearchResult `json:"results"`
}

type HybridSearchExperimentTimings struct {
	TextSearchMS   float64 `json:"textSearchMs"`
	DenseQueryMS   float64 `json:"denseQueryMs"`
	SparseQueryMS  float64 `json:"sparseQueryMs"`
	DenseSearchMS  float64 `json:"denseSearchMs"`
	SparseSearchMS float64 `json:"sparseSearchMs"`
}

type HybridSearchExperimentResponse struct {
	DenseModel    string                         `json:"denseModel"`
	SparseModel   string                         `json:"sparseModel"`
	DenseStatus   string                         `json:"denseStatus"`
	SparseStatus  string                         `json:"sparseStatus"`
	IndexedSparse int64                          `json:"indexedSparseNotes"`
	PendingSparse int64                          `json:"pendingSparseNotes"`
	Timings       HybridSearchExperimentTimings  `json:"timings"`
	TextOnly      hybridExperimentResultSet      `json:"textOnly"`
	Baseline      hybridExperimentResultSet      `json:"baseline"`
	SparseOnly    hybridExperimentResultSet      `json:"sparseOnly"`
	Triple        hybridExperimentResultSet      `json:"triple"`
}

type hybridExperimentRank struct {
	result     HybridSearchResult
	textRank   int
	denseRank  int
	sparseRank int
}

// hybridSearchExperiment compares the deployed hybrid ranking against
// FTS5+sparse and FTS5+dense+sparse without changing the normal search route.
func (s *Server) hybridSearchExperiment(w http.ResponseWriter, r *http.Request) {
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
		writeJSON(w, http.StatusOK, HybridSearchExperimentResponse{
			DenseModel: semantic.ModelID, SparseModel: semantic.SparseModelID,
			DenseStatus: "not_applicable", SparseStatus: "not_applicable",
		})
		return
	}
	settings, err := s.loadSettings(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load search settings")
		return
	}

	candidateLimit := hybridCandidateLimitForPage(page)
	withPrefix, filters, filterArgs := buildSearchFilterClauses(parsed)
	match := ftsMatchTerms(parsed.Terms)
	textStarted := time.Now()
	textResults, err := s.hybridTextCandidates(r, withPrefix, filters, filterArgs, match, candidateLimit)
	textSearchMS := float64(time.Since(textStarted).Microseconds()) / 1000
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not execute textual search")
		return
	}

	denseStatus, sparseStatus := "not_applicable", "not_applicable"
	var queryVector []float32
	var sparseTerms []semantic.SparseTerm
	var denseQueryMS, sparseQueryMS float64
	if len(parsed.Terms) > 0 {
		if s.indexer == nil {
			denseStatus, sparseStatus = "unavailable", "unavailable"
		} else {
			denseStatus, sparseStatus = "unavailable", "unavailable"
			queryText := strings.Join(parsed.Terms, " ")
			denseQueryStarted := time.Now()
			if vectors, embedErr := s.indexer.EmbedTextsContext(r.Context(), []string{queryText}); embedErr == nil && len(vectors) == 1 {
				queryVector = vectors[0]
				denseStatus = "ready"
			}
			denseQueryMS = float64(time.Since(denseQueryStarted).Microseconds()) / 1000

			sparseQueryStarted := time.Now()
			if terms, sparseErr := s.indexer.EmbedSparseQueryContext(r.Context(), queryText); sparseErr == nil {
				sparseTerms = terms
				sparseStatus = "ready"
			}
			sparseQueryMS = float64(time.Since(sparseQueryStarted).Microseconds()) / 1000
		}
	}

	denseCandidates := make([]semanticSearchCandidate, 0)
	var denseSearchMS, sparseSearchMS float64
	if denseStatus == "ready" {
		denseSearchStarted := time.Now()
		denseCandidates, err = s.hybridSemanticCandidates(r, withPrefix, filters, filterArgs, queryVector, candidateLimit)
		denseSearchMS = float64(time.Since(denseSearchStarted).Microseconds()) / 1000
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not execute dense retrieval")
			return
		}
	}
	sparseResults := make([]HybridSearchResult, 0)
	if sparseStatus == "ready" && len(sparseTerms) > 0 {
		sparseSearchStarted := time.Now()
		sparseResults, err = s.hybridSparseCandidates(r, withPrefix, filters, filterArgs, sparseTerms, candidateLimit)
		sparseSearchMS = float64(time.Since(sparseSearchStarted).Microseconds()) / 1000
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not execute sparse retrieval")
			return
		}
	}

	textOnly := mergeHybridExperimentResults(textResults, nil, nil, settings, false, false)
	baseline := mergeHybridExperimentResults(textResults, denseCandidates, nil, settings, denseStatus == "ready", false)
	sparseOnly := mergeHybridExperimentResults(textResults, nil, sparseResults, settings, false, sparseStatus == "ready")
	triple := mergeHybridExperimentResults(textResults, denseCandidates, sparseResults, settings, denseStatus == "ready", sparseStatus == "ready")

	indexed, pending := s.sparseIndexCounts(r)
	response := HybridSearchExperimentResponse{
		DenseModel: semantic.ModelID, SparseModel: semantic.SparseModelID,
		DenseStatus: denseStatus, SparseStatus: sparseStatus,
		IndexedSparse: indexed, PendingSparse: pending,
		Timings: HybridSearchExperimentTimings{
			TextSearchMS: textSearchMS, DenseQueryMS: denseQueryMS, SparseQueryMS: sparseQueryMS,
			DenseSearchMS: denseSearchMS, SparseSearchMS: sparseSearchMS,
		},
		TextOnly:   paginateHybridExperimentResults(textOnly, page),
		Baseline:   paginateHybridExperimentResults(baseline, page),
		SparseOnly: paginateHybridExperimentResults(sparseOnly, page),
		Triple:     paginateHybridExperimentResults(triple, page),
	}
	writePageHeaders(w, page, int64(len(triple)))
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) hybridSparseCandidates(
	r *http.Request,
	withPrefix string,
	filters []string,
	filterArgs []any,
	queryTerms []semantic.SparseTerm,
	candidateLimit int,
) ([]HybridSearchResult, error) {
	if len(queryTerms) == 0 {
		return []HybridSearchResult{}, nil
	}
	if candidateLimit < 1 {
		candidateLimit = hybridCandidateLimit
	}
	if candidateLimit > hybridMaxCandidateLimit {
		candidateLimit = hybridMaxCandidateLimit
	}

	var values strings.Builder
	queryArgs := make([]any, 0, len(queryTerms)*2)
	for index, term := range queryTerms {
		if index > 0 {
			values.WriteByte(',')
		}
		values.WriteString("(?,?)")
		queryArgs = append(queryArgs, int64(term.ID), float64(term.Weight))
	}
	prefix := strings.TrimSpace(withPrefix)
	if prefix == "" {
		prefix = "WITH "
	} else {
		prefix += ", "
	}
	prefix += "query_terms(term_id, query_weight) AS (VALUES " + values.String() + ")"

	clauses := append([]string{}, filters...)
	clauses = append(clauses, "d.model_id = ?", "d.note_updated_at = n.updated_at")
	args := append([]any{}, queryArgs...)
	args = append(args, filterArgs...)
	args = append(args, semantic.SparseModelID, candidateLimit)

	rows, err := s.db.QueryContext(r.Context(), prefix+`
		SELECT n.id, n.title, n.type, n.updated_at,
		       SUM(q.query_weight * t.weight) AS sparse_score,
		       n.content
		FROM query_terms q
		JOIN note_sparse_terms t ON t.term_id = q.term_id
		JOIN note_sparse_documents d ON d.note_id = t.note_id
		JOIN notes n ON n.id = t.note_id
		WHERE (
			CASE WHEN n.type IN ('text', 'code')
				THEN length(trim(n.content))
				ELSE length(trim(COALESCE(n.search_content, '')))
			END > 0
			OR EXISTS (
				SELECT 1 FROM attributes a
				WHERE a.note_id = n.id
				  AND (trim(a.name) <> '' OR trim(a.value) <> '')
			)
		) AND `+strings.Join(clauses, " AND ")+`
		GROUP BY n.id
		HAVING SUM(q.query_weight * t.weight) > 0
		ORDER BY sparse_score DESC, n.title COLLATE NOCASE, n.id
		LIMIT ?
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]HybridSearchResult, 0)
	for rows.Next() {
		var item HybridSearchResult
		var score float64
		var content string
		if err := rows.Scan(&item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &score, &content); err != nil {
			return nil, err
		}
		body := semantic.ExtractNoteBody(item.Type, content)
		item.Snippet = truncateSearchSnippet(body, 220)
		if item.Snippet == "" {
			item.Snippet = item.Title
		}
		item.MatchType = "sparse"
		item.Score = score
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func mergeHybridExperimentResults(
	textResults []HybridSearchResult,
	denseResults []semanticSearchCandidate,
	sparseResults []HybridSearchResult,
	settings appSettings,
	denseReady, sparseReady bool,
) []HybridSearchResult {
	merged := make(map[string]*hybridExperimentRank, len(textResults)+len(denseResults)+len(sparseResults))
	for rank, item := range textResults {
		entry := &hybridExperimentRank{result: item, textRank: rank + 1}
		merged[item.NoteID] = entry
	}
	for rank, candidate := range denseResults {
		entry := merged[candidate.result.NoteID]
		if entry == nil {
			entry = &hybridExperimentRank{result: candidate.result}
			merged[candidate.result.NoteID] = entry
		}
		entry.denseRank = rank + 1
		if entry.textRank == 0 {
			entry.result.Snippet = candidate.result.Snippet
		}
	}
	for rank, candidate := range sparseResults {
		entry := merged[candidate.NoteID]
		if entry == nil {
			entry = &hybridExperimentRank{result: candidate}
			merged[candidate.NoteID] = entry
		}
		entry.sparseRank = rank + 1
		if entry.textRank == 0 && entry.denseRank == 0 {
			entry.result.Snippet = candidate.Snippet
		}
	}

	textWeight := settings.SearchTextWeight
	semanticWeight := settings.SearchSemanticWeight
	if !denseReady && !sparseReady {
		textWeight, semanticWeight = 100, 0
	}
	denseWeight, sparseWeight := int64(0), int64(0)
	switch {
	case denseReady && sparseReady:
		denseWeight = semanticWeight / 2
		sparseWeight = semanticWeight - denseWeight
	case denseReady:
		denseWeight = semanticWeight
	case sparseReady:
		sparseWeight = semanticWeight
	}

	results := make([]HybridSearchResult, 0, len(merged))
	for _, entry := range merged {
		score := 0.0
		matchCount := 0
		if entry.textRank > 0 {
			score += float64(textWeight) / float64(hybridRRFConstant+entry.textRank)
			matchCount++
			entry.result.MatchType = "text"
		}
		if entry.denseRank > 0 && denseReady {
			score += float64(denseWeight) / float64(hybridRRFConstant+entry.denseRank)
			matchCount++
			entry.result.MatchType = "semantic"
		}
		if entry.sparseRank > 0 && sparseReady {
			score += float64(sparseWeight) / float64(hybridRRFConstant+entry.sparseRank)
			matchCount++
			entry.result.MatchType = "sparse"
		}
		if matchCount > 1 {
			if entry.textRank > 0 && entry.denseRank > 0 && entry.sparseRank == 0 {
				entry.result.MatchType = "both"
			} else {
				entry.result.MatchType = "multiple"
			}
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
	return results
}

func paginateHybridExperimentResults(results []HybridSearchResult, page pagination) hybridExperimentResultSet {
	total := len(results)
	start := page.Offset
	if start > total {
		start = total
	}
	end := start + page.Limit
	if end > total {
		end = total
	}
	items := append([]HybridSearchResult{}, results[start:end]...)
	if items == nil {
		items = []HybridSearchResult{}
	}
	return hybridExperimentResultSet{Total: total, Results: items}
}

func (s *Server) sparseIndexCounts(r *http.Request) (indexed, pending int64) {
	_ = s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM note_sparse_documents
		WHERE model_id = ?
	`, semantic.SparseModelID).Scan(&indexed)
	_ = s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM notes n
		LEFT JOIN note_sparse_documents d ON d.note_id = n.id
		LEFT JOIN note_embedding_skips s ON s.note_id = n.id
		WHERE n.is_deleted = 0
		  AND (d.note_id IS NULL OR d.model_id <> ? OR d.note_updated_at <> n.updated_at)
		  AND (s.note_id IS NULL OR s.note_updated_at <> n.updated_at)
	`, semantic.SparseModelID).Scan(&pending)
	return indexed, pending
}
