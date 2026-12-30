package httpapi

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

type mtebCorpusRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type mtebQueryRow struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type mtebQrelRow struct {
	QueryID  string  `json:"query_id"`
	CorpusID string  `json:"corpus_id"`
	Score    float64 `json:"score"`
}

type mtebDatasetFiles struct {
	Corpus  []mtebCorpusRow
	Queries []mtebQueryRow
	Qrels   []mtebQrelRow
}

type mtebRetrievalMetrics struct {
	Queries     int     `json:"queries"`
	NDCGAt10    float64 `json:"ndcg_at_10"`
	MRRAt10     float64 `json:"mrr_at_10"`
	RecallAt10  float64 `json:"recall_at_10"`
	Precision10 float64 `json:"precision_at_10"`
}

type mtebLatencyMetrics struct {
	P50MS  float64 `json:"p50_ms"`
	P95MS  float64 `json:"p95_ms"`
	MeanMS float64 `json:"mean_ms"`
}

type mtebExperimentResult struct {
	Metrics mtebRetrievalMetrics `json:"metrics"`
	Latency mtebLatencyMetrics   `json:"latency"`
}

type mtebDatasetReport struct {
	Name                       string               `json:"name"`
	CorpusDocuments            int                  `json:"corpus_documents"`
	Queries                    int                  `json:"queries"`
	QueriesEvaluated           int                  `json:"queries_evaluated"`
	QueriesSkippedTooLong      int                  `json:"queries_skipped_over_api_limit"`
	QueriesSkippedNoQrels      int                  `json:"queries_without_positive_qrels"`
	JudgedPairs                int                  `json:"judged_pairs"`
	IndexedNotes               int64                `json:"indexed_notes"`
	SparseIndexedNotes         int64                `json:"sparse_indexed_notes"`
	SparseTermRows             int64                `json:"sparse_term_rows"`
	DenseVectorBytes           int64                `json:"dense_vector_bytes"`
	SQLitePageBytes            int64                `json:"sqlite_page_bytes"`
	IndexingSeconds            float64              `json:"indexing_seconds"`
	GoProcessRSSBeforeIndexMiB float64              `json:"go_process_rss_before_index_mib"`
	GoProcessRSSAfterIndexMiB  float64              `json:"go_process_rss_after_index_mib"`
	WorkerRSSAfterIndexMiB     float64              `json:"rust_worker_rss_after_index_mib"`
	TextOnly                   mtebExperimentResult `json:"fts5_only"`
	DenseHybrid                mtebExperimentResult `json:"fts5_plus_pititinga"`
	SparseHybrid               mtebExperimentResult `json:"fts5_plus_ambore"`
	TripleHybrid               mtebExperimentResult `json:"fts5_plus_both"`
	EndToEndLatency            mtebLatencyMetrics   `json:"end_to_end_latency"`
}

type mtebExperimentSet int

const (
	mtebTextOnly mtebExperimentSet = iota
	mtebDenseHybrid
	mtebSparseHybrid
	mtebTripleHybrid
)

func TestMTEBRetrievalBenchmark(t *testing.T) {
	dataDir := strings.TrimSpace(os.Getenv("MTEB_DATA_DIR"))
	workerPath := strings.TrimSpace(os.Getenv("NOTES_EMBEDDING_WORKER"))
	if dataDir == "" || workerPath == "" {
		t.Skip("set MTEB_DATA_DIR and NOTES_EMBEDDING_WORKER to run the full PT-BR retrieval benchmark")
	}
	if _, err := os.Stat(workerPath); err != nil {
		t.Fatalf("embedding worker %q: %v", workerPath, err)
	}

	names := []string{"quati", "faq_bacen"}
	var reports []mtebDatasetReport
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			files, err := loadMTEBDataset(filepath.Join(dataDir, name))
			if err != nil {
				t.Fatal(err)
			}
			report := runMTEBDataset(t, name, files, workerPath)
			reports = append(reports, report)
		})
	}
	output := map[string]any{
		"schema_version": 1,
		"dense_model":    os.Getenv("EMBEDDING_MODEL"),
		"sparse_model":   os.Getenv("SPARSE_RETRIEVAL_MODEL"),
		"top_k":          10,
		"datasets":       reports,
	}
	encoded, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("MTEB_BENCHMARK_JSON=%s\n", encoded)
	if path := strings.TrimSpace(os.Getenv("MTEB_RESULT_PATH")); path != "" {
		if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
			t.Fatalf("write benchmark report: %v", err)
		}
	}
}

func loadMTEBDataset(directory string) (mtebDatasetFiles, error) {
	var files mtebDatasetFiles
	var err error
	if files.Corpus, err = readMTEBJSONL[mtebCorpusRow](filepath.Join(directory, "corpus.jsonl")); err != nil {
		return files, err
	}
	if files.Queries, err = readMTEBJSONL[mtebQueryRow](filepath.Join(directory, "queries.jsonl")); err != nil {
		return files, err
	}
	if files.Qrels, err = readMTEBJSONL[mtebQrelRow](filepath.Join(directory, "qrels.jsonl")); err != nil {
		return files, err
	}
	if len(files.Corpus) == 0 || len(files.Queries) == 0 || len(files.Qrels) == 0 {
		return files, fmt.Errorf("%s has an empty corpus, query set or qrels", directory)
	}

	corpusIDs := make(map[string]struct{}, len(files.Corpus))
	for _, row := range files.Corpus {
		if row.ID == "" || strings.TrimSpace(row.Text) == "" {
			return files, fmt.Errorf("%s contains an empty corpus ID or text", directory)
		}
		if _, exists := corpusIDs[row.ID]; exists {
			return files, fmt.Errorf("%s contains duplicate corpus ID %q", directory, row.ID)
		}
		corpusIDs[row.ID] = struct{}{}
	}
	queryIDs := make(map[string]struct{}, len(files.Queries))
	for _, row := range files.Queries {
		if row.ID == "" || strings.TrimSpace(row.Text) == "" {
			return files, fmt.Errorf("%s contains an empty query ID or text", directory)
		}
		if _, exists := queryIDs[row.ID]; exists {
			return files, fmt.Errorf("%s contains duplicate query ID %q", directory, row.ID)
		}
		queryIDs[row.ID] = struct{}{}
	}
	for _, qrel := range files.Qrels {
		if _, exists := queryIDs[qrel.QueryID]; !exists {
			return files, fmt.Errorf("%s qrels reference unknown query %q", directory, qrel.QueryID)
		}
		if _, exists := corpusIDs[qrel.CorpusID]; !exists {
			return files, fmt.Errorf("%s qrels reference unknown document %q", directory, qrel.CorpusID)
		}
	}
	return files, nil
}

func readMTEBJSONL[T any](path string) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	var rows []T
	line := 0
	for scanner.Scan() {
		line++
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var row T
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return nil, fmt.Errorf("decode %s line %d: %w", path, line, err)
		}
		rows = append(rows, row)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return rows, nil
}

func runMTEBDataset(t *testing.T, name string, files mtebDatasetFiles, workerPath string) mtebDatasetReport {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), name+".db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := "2026-12-30T00:00:00.000Z"
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	statement, err := tx.Prepare(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES(?, ?, 'text', 'text/plain', ?, ?, ?)
	`)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	for index, document := range files.Corpus {
		id := name + "_" + document.ID
		if _, err := statement.Exec(id, document.Title, document.Text, now, now); err != nil {
			_ = statement.Close()
			_ = tx.Rollback()
			t.Fatalf("import corpus document %d (%s): %v", index, document.ID, err)
		}
	}
	if err := statement.Close(); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	blobDir := filepath.Join(t.TempDir(), "blobs")
	handler, err := NewWithOptions(db, nil, blobDir, "", ServerOptions{EmbeddingWorkerPath: workerPath})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := handler.Close(ctx); err != nil {
			t.Errorf("close benchmark handler: %v", err)
		}
	}()

	indexStarted := time.Now()
	indexingRSS := processRSSMiB()
	waitForMTEBIndex(t, handler.server, len(files.Corpus), 45*time.Minute)
	indexingSeconds := time.Since(indexStarted).Seconds()
	goProcessRSSAfterIndex := processRSSMiB()
	workerRSSAfterIndex := handler.server.indexer.WorkerRSSMiB()

	qrelsByQuery := make(map[string]map[string]float64, len(files.Queries))
	for _, qrel := range files.Qrels {
		if qrel.Score <= 0 {
			continue
		}
		if qrelsByQuery[qrel.QueryID] == nil {
			qrelsByQuery[qrel.QueryID] = make(map[string]float64)
		}
		qrelsByQuery[qrel.QueryID][qrel.CorpusID] = qrel.Score
	}

	accumulators := [4]mtebMetricAccumulator{}
	queriesSkippedTooLong, queriesSkippedNoQrels := 0, 0
	textLatencies := make([]float64, 0, len(files.Queries))
	denseLatencies := make([]float64, 0, len(files.Queries))
	sparseLatencies := make([]float64, 0, len(files.Queries))
	tripleLatencies := make([]float64, 0, len(files.Queries))
	apiLatencies := make([]float64, 0, len(files.Queries))
	for queryIndex, query := range files.Queries {
		if len([]byte(query.Text)) > maxSearchQueryBytes {
			queriesSkippedTooLong++
			continue
		}
		relevant := qrelsByQuery[query.ID]
		if len(relevant) == 0 {
			queriesSkippedNoQrels++
			continue
		}
		values := url.Values{}
		values.Set("q", query.Text)
		values.Set("limit", "50")
		request := httptest.NewRequest(http.MethodGet, "/api/search/hybrid/experiment?"+values.Encode(), nil)
		recorder := httptest.NewRecorder()
		requestStarted := time.Now()
		handler.ServeHTTP(recorder, request)
		totalMS := float64(time.Since(requestStarted).Microseconds()) / 1000
		if recorder.Code != http.StatusOK {
			t.Fatalf("query %d/%d (%s) returned HTTP %d: %s", queryIndex+1, len(files.Queries), query.ID, recorder.Code, recorder.Body.String())
		}
		var response HybridSearchExperimentResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode experiment response for query %s: %v", query.ID, err)
		}
		if response.DenseStatus != "ready" || response.SparseStatus != "ready" {
			t.Fatalf("query %s model statuses = dense:%s sparse:%s", query.ID, response.DenseStatus, response.SparseStatus)
		}
		if response.PendingSparse != 0 {
			t.Fatalf("query %s has %d sparse documents pending", query.ID, response.PendingSparse)
		}

		sets := []hybridExperimentResultSet{
			response.TextOnly,
			response.Baseline,
			response.SparseOnly,
			response.Triple,
		}
		for index, resultSet := range sets {
			accumulators[index].add(mtebMetricsAt10(resultSet.Results, name, relevant))
		}
		textTime := response.Timings.TextSearchMS
		denseTime := textTime + response.Timings.DenseQueryMS + response.Timings.DenseSearchMS
		sparseTime := textTime + response.Timings.SparseQueryMS + response.Timings.SparseSearchMS
		tripleTime := denseTime + response.Timings.SparseQueryMS + response.Timings.SparseSearchMS
		textLatencies = append(textLatencies, textTime)
		denseLatencies = append(denseLatencies, denseTime)
		sparseLatencies = append(sparseLatencies, sparseTime)
		tripleLatencies = append(tripleLatencies, tripleTime)
		apiLatencies = append(apiLatencies, totalMS)
		if (queryIndex+1)%25 == 0 || queryIndex+1 == len(files.Queries) {
			t.Logf("%s: evaluated %d/%d queries; last request %.2f ms",
				name, queryIndex+1, len(files.Queries), totalMS)
		}
	}

	pageCount, pageSize, err := sqlitePageStats(db)
	if err != nil {
		t.Fatal(err)
	}
	var indexedNotes, sparseIndexedNotes, sparseRows, denseBytes int64
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM note_embeddings e
		JOIN notes n ON n.id = e.note_id
		WHERE e.note_updated_at = n.updated_at
	`).Scan(&indexedNotes); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_sparse_documents WHERE model_id = ?`, semantic.SparseModelID).Scan(&sparseIndexedNotes); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM note_sparse_terms").Scan(&sparseRows); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COALESCE(SUM(length(vector)), 0) FROM note_embeddings").Scan(&denseBytes); err != nil {
		t.Fatal(err)
	}

	return mtebDatasetReport{
		Name:                  name,
		CorpusDocuments:       len(files.Corpus),
		Queries:               len(files.Queries),
		QueriesEvaluated:      accumulators[0].queries,
		QueriesSkippedTooLong: queriesSkippedTooLong,
		QueriesSkippedNoQrels: queriesSkippedNoQrels,
		JudgedPairs:           len(files.Qrels),
		IndexedNotes:          indexedNotes,
		SparseIndexedNotes:    sparseIndexedNotes,
		SparseTermRows:        sparseRows,
		DenseVectorBytes:      denseBytes,
		SQLitePageBytes:       int64(pageCount) * int64(pageSize),
		IndexingSeconds:       indexingSeconds,
		GoProcessRSSBeforeIndexMiB: indexingRSS,
		GoProcessRSSAfterIndexMiB: goProcessRSSAfterIndex,
		WorkerRSSAfterIndexMiB: workerRSSAfterIndex,
		TextOnly:              mtebExperimentResult{Metrics: accumulators[0].average(), Latency: summarizeLatency(textLatencies)},
		DenseHybrid:           mtebExperimentResult{Metrics: accumulators[1].average(), Latency: summarizeLatency(denseLatencies)},
		SparseHybrid:          mtebExperimentResult{Metrics: accumulators[2].average(), Latency: summarizeLatency(sparseLatencies)},
		TripleHybrid:          mtebExperimentResult{Metrics: accumulators[3].average(), Latency: summarizeLatency(tripleLatencies)},
		EndToEndLatency:       summarizeLatency(apiLatencies),
	}
}

type mtebMetricAccumulator struct {
	queries   int
	ndcg      float64
	mrr       float64
	recall    float64
	precision float64
}

func (a *mtebMetricAccumulator) add(metrics mtebRetrievalMetrics) {
	a.queries += metrics.Queries
	a.ndcg += metrics.NDCGAt10 * float64(metrics.Queries)
	a.mrr += metrics.MRRAt10 * float64(metrics.Queries)
	a.recall += metrics.RecallAt10 * float64(metrics.Queries)
	a.precision += metrics.Precision10 * float64(metrics.Queries)
}

func (a mtebMetricAccumulator) average() mtebRetrievalMetrics {
	if a.queries == 0 {
		return mtebRetrievalMetrics{}
	}
	denominator := float64(a.queries)
	return mtebRetrievalMetrics{
		Queries:     a.queries,
		NDCGAt10:    a.ndcg / denominator,
		MRRAt10:     a.mrr / denominator,
		RecallAt10:  a.recall / denominator,
		Precision10: a.precision / denominator,
	}
}

func mtebMetricsAt10(results []HybridSearchResult, dataset string, relevant map[string]float64) mtebRetrievalMetrics {
	firstRelevantRank := 0
	topTenHits := 0
	dcg := 0.0
	for rank, item := range results {
		corpusID := strings.TrimPrefix(item.NoteID, dataset+"_")
		score := relevant[corpusID]
		if score <= 0 {
			continue
		}
		if rank < 10 {
			topTenHits++
		}
		if firstRelevantRank == 0 && rank < 10 {
			firstRelevantRank = rank + 1
		}
		if rank < 10 {
			dcg += (math.Pow(2, score) - 1) / math.Log2(float64(rank+2))
		}
	}
	if len(relevant) == 0 {
		return mtebRetrievalMetrics{}
	}
	ideal := make([]float64, 0, len(relevant))
	for _, score := range relevant {
		ideal = append(ideal, score)
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(ideal)))
	idcg := 0.0
	for rank, score := range ideal {
		if rank == 10 {
			break
		}
		idcg += (math.Pow(2, score) - 1) / math.Log2(float64(rank+2))
	}
	mrr := 0.0
	if firstRelevantRank > 0 {
		mrr = 1 / float64(firstRelevantRank)
	}
	return mtebRetrievalMetrics{
		Queries:     1,
		NDCGAt10:    safeDivide(dcg, idcg),
		MRRAt10:     mrr,
		RecallAt10:  float64(topTenHits) / float64(len(relevant)),
		Precision10: float64(topTenHits) / 10,
	}
}

func hitsInTopTen(results []HybridSearchResult, dataset string, relevant map[string]float64) int {
	hits := 0
	for index, item := range results {
		if index == 10 {
			break
		}
		if relevant[strings.TrimPrefix(item.NoteID, dataset+"_")] > 0 {
			hits++
		}
	}
	return hits
}

func safeDivide(numerator, denominator float64) float64 {
	if denominator == 0 {
		return 0
	}
	return numerator / denominator
}

func summarizeLatency(values []float64) mtebLatencyMetrics {
	return mtebLatencyMetrics{
		P50MS:  percentile(values, 0.50),
		P95MS:  percentile(values, 0.95),
		MeanMS: mean(values),
	}
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	index := int(math.Ceil(p*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	total := 0.0
	for _, value := range values {
		total += value
	}
	return total / float64(len(values))
}

func waitForMTEBIndex(t *testing.T, server *Server, wanted int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	lastLog := time.Now()
	for {
		var indexed int
		err := server.db.QueryRow(`
			SELECT COUNT(*)
			FROM notes n
			JOIN note_embeddings e ON e.note_id = n.id
			JOIN note_sparse_documents d ON d.note_id = n.id
			WHERE n.is_deleted = 0
			  AND e.model_id = ? AND e.note_updated_at = n.updated_at
			  AND d.model_id = ? AND d.note_updated_at = n.updated_at
		`, semantic.ModelID, semantic.SparseModelID).Scan(&indexed)
		if err != nil {
			t.Fatal(err)
		}
		if indexed == wanted {
			return
		}
		if workerErr := server.indexer.LastError(); workerErr != "" {
			t.Fatalf("semantic indexer failed while indexing PT-BR corpus: indexed %d/%d notes; worker error: %s", indexed, wanted, workerErr)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out indexing PT-BR corpus: indexed %d/%d notes", indexed, wanted)
		}
		if time.Since(lastLog) >= 30*time.Second {
			t.Logf("indexing PT-BR corpus: %d/%d notes indexed; worker error: %s", indexed, wanted, server.indexer.LastError())
			lastLog = time.Now()
		}
		<-ticker.C
	}
}

func sqlitePageStats(db *sql.DB) (int64, int64, error) {
	var pages, pageSize int64
	if err := db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		return 0, 0, err
	}
	if err := db.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, 0, err
	}
	return pages, pageSize, nil
}

func processRSSMiB() float64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kib, parseErr := strconv.ParseInt(fields[1], 10, 64)
				if parseErr == nil {
					return float64(kib) / 1024
				}
			}
		}
	}
	return 0
}
