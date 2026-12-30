package semantic

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// TestFakeEmbeddingWorkerProcess is not a real test. When the environment
// variable is set it impersonates the Rust worker executable for the tests
// below, using line-delimited JSON over stdin/stdout.
func TestFakeEmbeddingWorkerProcess(t *testing.T) {
	if os.Getenv("GO_WANT_EMBEDDING_WORKER") != "1" {
		return
	}

	logPath := os.Getenv("FAKE_WORKER_LOG")
	appendLog := func(line string) {
		if logPath == "" {
			return
		}
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		_, _ = fmt.Fprintln(file, line)
		_ = file.Close()
	}
	appendLog(fmt.Sprintf("start %d", os.Getpid()))

	if sleepMillis := os.Getenv("FAKE_WORKER_SLEEP_MS"); sleepMillis != "" {
		var millis int
		if _, err := fmt.Sscanf(sleepMillis, "%d", &millis); err == nil && millis > 0 {
			time.Sleep(time.Duration(millis) * time.Millisecond)
		}
	}
	if os.Getenv("FAKE_WORKER_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "falha simulada do worker")
		os.Exit(1)
	}

	reader := bufio.NewReaderSize(os.Stdin, 64*1024)
	writer := bufio.NewWriterSize(os.Stdout, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) && len(line) == 0 {
			os.Exit(0)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var request workerRequest
		if err := json.Unmarshal(line, &request); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		appendLog("request " + request.Mode)
		if os.Getenv("FAKE_WORKER_FAIL_SPARSE") == "1" && (request.Mode == "sparse_document" || request.Mode == "sparse_query") {
			fmt.Fprintln(os.Stderr, "falha simulada do modelo esparso")
			os.Exit(1)
		}
		response := workerResponse{Dimensions: testEmbeddingDimensions}
		if request.Mode == "sparse_document" || request.Mode == "sparse_query" {
			response.ModelID = SparseModelID
			response.Dimensions = 100
			response.SparseItems = make([]workerSparseOutput, 0, len(request.Items))
			for _, item := range request.Items {
				response.SparseItems = append(response.SparseItems, workerSparseOutput{ID: item.ID, Indices: []uint32{2, 7}, Weights: []float32{1.5, 0.75}})
			}
		} else {
			response.ModelID = ModelID
		}
		response.Items = make([]workerOutput, 0, len(request.Items))
		for _, item := range request.Items {
			vector := make([]float32, testEmbeddingDimensions)
			vector[0] = 1
			response.Items = append(response.Items, workerOutput{ID: item.ID, Embedding: vector})
		}
		if err := json.NewEncoder(writer).Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if err := writer.Flush(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}

		// Simulate a worker that dies unexpectedly between two batches.
		if marker := os.Getenv("FAKE_WORKER_CRASH_MARKER"); marker != "" {
			if _, err := os.Stat(marker); errors.Is(err, os.ErrNotExist) {
				if err := os.WriteFile(marker, []byte("crashed"), 0o600); err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
				os.Exit(1)
			}
		}
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func fakeWorkerScript(t *testing.T, env map[string]string) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(t.TempDir(), "fake-embedding-worker.sh")
	var script strings.Builder
	script.WriteString("#!/bin/sh\n")
	script.WriteString("export GO_WANT_EMBEDDING_WORKER=1\n")
	for key, value := range env {
		fmt.Fprintf(&script, "export %s=%s\n", key, shellQuote(value))
	}
	fmt.Fprintf(&script, "exec %s -test.run '^TestFakeEmbeddingWorkerProcess$' -- \"$@\"\n", shellQuote(executable))
	if err := os.WriteFile(scriptPath, []byte(script.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

func openIndexerTestDB(t testing.TB) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "indexer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE notes (
			id TEXT PRIMARY KEY, title TEXT NOT NULL, type TEXT NOT NULL,
			content TEXT NOT NULL, updated_at TEXT NOT NULL, is_deleted INTEGER NOT NULL
		)`,
		`CREATE TABLE note_embeddings (
			note_id TEXT PRIMARY KEY, model_id TEXT NOT NULL, dimensions INTEGER NOT NULL,
			vector BLOB NOT NULL, note_updated_at TEXT NOT NULL, embedded_at TEXT NOT NULL
		)`,
		`CREATE TABLE note_sparse_documents (
			note_id TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE, model_id TEXT NOT NULL, vocabulary_size INTEGER NOT NULL,
			note_updated_at TEXT NOT NULL, indexed_at TEXT NOT NULL
		)`,
		`CREATE TABLE note_sparse_terms (
			note_id TEXT NOT NULL REFERENCES note_sparse_documents(note_id) ON DELETE CASCADE, term_id INTEGER NOT NULL, weight REAL NOT NULL,
			PRIMARY KEY(note_id, term_id)
		)`,
		`CREATE TABLE note_embedding_skips (
			note_id TEXT PRIMARY KEY, note_updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE attributes (
			id TEXT PRIMARY KEY, note_id TEXT NOT NULL,
			name TEXT NOT NULL, value TEXT NOT NULL, position INTEGER NOT NULL DEFAULT 0
		)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func insertIndexerNote(t testing.TB, db *sql.DB, note noteSnapshot) {
	t.Helper()
	if note.Type == "" {
		note.Type = "text"
	}
	if note.Title == "" {
		note.Title = note.ID
	}
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, content, updated_at, is_deleted)
		VALUES(?, ?, ?, ?, ?, 0)
	`, note.ID, note.Title, note.Type, note.Content, note.UpdatedAt); err != nil {
		t.Fatal(err)
	}
}

func logEntries(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var entries []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line != "" {
			entries = append(entries, line)
		}
	}
	return entries
}

func countLogPrefix(entries []string, prefix string) int {
	count := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry, prefix) {
			count++
		}
	}
	return count
}

func TestEmbedSparseQueryContextUsesSparseWorkerMode(t *testing.T) {
	indexer := &Indexer{
		workerPath:     fakeWorkerScript(t, nil),
		requestTimeout: 5 * time.Second,
	}
	t.Cleanup(indexer.disposeWorker)

	terms, err := indexer.EmbedSparseQueryContext(context.Background(), "persistência de dados")
	if err != nil {
		t.Fatal(err)
	}
	if len(terms) != 2 {
		t.Fatalf("sparse query terms = %#v, want two terms", terms)
	}
	if terms[0] != (SparseTerm{ID: 2, Weight: 1.5}) || terms[1] != (SparseTerm{ID: 7, Weight: 0.75}) {
		t.Fatalf("sparse query terms = %#v, unexpected IDs or weights", terms)
	}
}

func TestWorkerProcessIsReusedAcrossBatches(t *testing.T) {
	db := openIndexerTestDB(t)
	first := noteSnapshot{ID: "note-a", Title: "Nota A", Type: "text", Content: "primeiro corpo", UpdatedAt: "2025-01-01"}
	second := noteSnapshot{ID: "note-b", Title: "Nota B", Type: "text", Content: "segundo corpo", UpdatedAt: "2025-01-02"}
	insertIndexerNote(t, db, first)
	insertIndexerNote(t, db, second)

	logPath := filepath.Join(t.TempDir(), "worker.log")
	indexer := &Indexer{
		db:             db,
		workerPath:     fakeWorkerScript(t, map[string]string{"FAKE_WORKER_LOG": logPath}),
		requestTimeout: 5 * time.Second,
	}
	t.Cleanup(indexer.disposeWorker)

	if err := indexer.processBatch([]noteSnapshot{first}); err != nil {
		t.Fatalf("first batch: %v", err)
	}
	if err := indexer.processBatch([]noteSnapshot{second}); err != nil {
		t.Fatalf("second batch: %v", err)
	}

	entries := logEntries(t, logPath)
	if starts := countLogPrefix(entries, "start "); starts != 1 {
		t.Fatalf("worker starts = %d, want 1 (persistent process reused); log = %v", starts, entries)
	}
	if requests := countLogPrefix(entries, "request"); requests != 4 {
		t.Fatalf("worker requests = %d, want 4 (dense + sparse per batch); log = %v", requests, entries)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_embeddings`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("stored embeddings = %d, want 2", count)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_sparse_documents`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("stored sparse documents = %d, want 2", count)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_sparse_terms`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 4 {
		t.Fatalf("stored sparse terms = %d, want 4", count)
	}
}

func TestWorkerProcessRestartsAfterCrashBetweenBatches(t *testing.T) {
	db := openIndexerTestDB(t)
	first := noteSnapshot{ID: "note-a", Title: "Nota A", Type: "text", Content: "primeiro corpo", UpdatedAt: "2025-01-01"}
	second := noteSnapshot{ID: "note-b", Title: "Nota B", Type: "text", Content: "segundo corpo", UpdatedAt: "2025-01-02"}
	insertIndexerNote(t, db, first)
	insertIndexerNote(t, db, second)

	dir := t.TempDir()
	logPath := filepath.Join(dir, "worker.log")
	markerPath := filepath.Join(dir, "crashed-once")
	indexer := &Indexer{
		db: db,
		workerPath: fakeWorkerScript(t, map[string]string{
			"FAKE_WORKER_LOG":          logPath,
			"FAKE_WORKER_CRASH_MARKER": markerPath,
		}),
		requestTimeout: 5 * time.Second,
	}
	t.Cleanup(indexer.disposeWorker)

	if err := indexer.processBatch([]noteSnapshot{first}); err != nil {
		t.Fatalf("first batch: %v", err)
	}
	if err := indexer.processBatch([]noteSnapshot{second}); err != nil {
		t.Fatalf("second batch after worker death: %v", err)
	}

	entries := logEntries(t, logPath)
	if starts := countLogPrefix(entries, "start "); starts != 2 {
		t.Fatalf("worker starts = %d, want 2 after crash recovery; log = %v", starts, entries)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_embeddings`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("stored embeddings = %d, want 2", count)
	}
}

func TestWorkerProcessTimeoutKillsAndResetsWorker(t *testing.T) {
	db := openIndexerTestDB(t)
	note := noteSnapshot{ID: "note-a", Title: "Nota A", Type: "text", Content: "corpo", UpdatedAt: "2025-01-01"}
	insertIndexerNote(t, db, note)

	indexer := &Indexer{
		db:             db,
		workerPath:     fakeWorkerScript(t, map[string]string{"FAKE_WORKER_SLEEP_MS": "5000"}),
		requestTimeout: 100 * time.Millisecond,
	}
	t.Cleanup(indexer.disposeWorker)

	started := time.Now()
	err := indexer.processBatch([]noteSnapshot{note})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("processBatch error = %v, want timeout", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("timeout took %s, worker was not stopped promptly", elapsed)
	}
	if indexer.worker != nil {
		t.Fatal("worker session was not reset after timeout")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_embeddings`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stored embeddings after timeout = %d, want 0", count)
	}
}

func TestWorkerProcessReportsStderrOnFailure(t *testing.T) {
	db := openIndexerTestDB(t)
	note := noteSnapshot{ID: "note-a", Title: "Nota A", Type: "text", Content: "corpo", UpdatedAt: "2025-01-01"}
	insertIndexerNote(t, db, note)

	indexer := &Indexer{
		db:             db,
		workerPath:     fakeWorkerScript(t, map[string]string{"FAKE_WORKER_FAIL": "1"}),
		requestTimeout: 5 * time.Second,
	}
	t.Cleanup(indexer.disposeWorker)

	err := indexer.processBatch([]noteSnapshot{note})
	if err == nil || !strings.Contains(err.Error(), "falha simulada do worker") {
		t.Fatalf("processBatch error = %v, want worker stderr detail", err)
	}
	if indexer.worker != nil {
		t.Fatal("worker session was not reset after failure")
	}
}

func TestReadLineLimited(t *testing.T) {
	reader := bufio.NewReaderSize(strings.NewReader("primeira linha\nsegunda\n"), 4)
	line, err := readLineLimited(reader, 64)
	if err != nil || string(line) != "primeira linha" {
		t.Fatalf("first line = %q, %v", line, err)
	}
	line, err = readLineLimited(reader, 64)
	if err != nil || string(line) != "segunda" {
		t.Fatalf("second line = %q, %v", line, err)
	}
	if _, err := readLineLimited(reader, 64); !errors.Is(err, io.EOF) {
		t.Fatalf("end error = %v, want EOF", err)
	}

	oversized := bufio.NewReaderSize(strings.NewReader(strings.Repeat("x", 20)+"\n"), 4)
	if _, err := readLineLimited(oversized, 10); err == nil {
		t.Fatal("readLineLimited accepted an oversized response")
	}
}

func TestIndexerCloseCancelsInFlightWorkerRequest(t *testing.T) {
	db := openIndexerTestDB(t)
	insertIndexerNote(t, db, noteSnapshot{
		ID: "note-close", Title: "Nota de encerramento", Type: "text",
		Content: "conteúdo que será indexado", UpdatedAt: "2026-12-29T00:00:00Z",
	})

	logPath := filepath.Join(t.TempDir(), "worker-close.log")
	indexer := NewIndexer(db, fakeWorkerScript(t, map[string]string{
		"FAKE_WORKER_LOG":      logPath,
		"FAKE_WORKER_SLEEP_MS": "10000",
	}))

	deadline := time.Now().Add(3 * time.Second)
	for {
		data, err := os.ReadFile(logPath)
		if err == nil && strings.Contains(string(data), "start ") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("embedding worker did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := time.Now()
	if err := indexer.Close(ctx); err != nil {
		t.Fatalf("close indexer: %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("closing indexer took %s; expected the in-flight worker to be cancelled promptly", elapsed)
	}
	if indexer.worker != nil {
		t.Fatal("worker process remained attached after indexer close")
	}
	select {
	case <-indexer.done:
	default:
		t.Fatal("indexer background loop is still running after Close returned")
	}
}

func TestSparseWorkerFailureDoesNotBlockDenseIndex(t *testing.T) {
	db := openIndexerTestDB(t)
	note := noteSnapshot{
		ID: "note-isolated", Title: "Nota de isolamento", Type: "text",
		Content: "Conteúdo para testar o isolamento entre modelos.", UpdatedAt: "2026-12-30T00:00:00Z",
	}
	insertIndexerNote(t, db, note)

	failedWorker := &Indexer{
		db: db,
		workerPath: fakeWorkerScript(t, map[string]string{
			"FAKE_WORKER_FAIL_SPARSE": "1",
		}),
		requestTimeout: 5 * time.Second,
	}
	if err := failedWorker.processBatch([]noteSnapshot{note}); err == nil || !strings.Contains(err.Error(), "falha simulada do modelo esparso") {
		t.Fatalf("processBatch error = %v, want simulated sparse-model failure", err)
	}
	_ = failedWorker.Close(context.Background())

	var denseCount, sparseCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_embeddings WHERE note_id = ?`, note.ID).Scan(&denseCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_sparse_documents WHERE note_id = ?`, note.ID).Scan(&sparseCount); err != nil {
		t.Fatal(err)
	}
	if denseCount != 1 || sparseCount != 0 {
		t.Fatalf("indexes after sparse failure = dense %d, sparse %d; want dense 1, sparse 0", denseCount, sparseCount)
	}

	pending, err := failedWorker.pendingBatch()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].ID != note.ID {
		t.Fatalf("pending notes after sparse failure = %#v, want only %s", pending, note.ID)
	}

	logPath := filepath.Join(t.TempDir(), "sparse-retry.log")
	recovery := &Indexer{
		db: db,
		workerPath: fakeWorkerScript(t, map[string]string{
			"FAKE_WORKER_LOG": logPath,
		}),
		requestTimeout: 5 * time.Second,
	}
	if err := recovery.processBatch(pending); err != nil {
		t.Fatalf("retry sparse index without re-embedding dense note: %v", err)
	}
	_ = recovery.Close(context.Background())

	requests := make([]string, 0)
	for _, entry := range logEntries(t, logPath) {
		if strings.HasPrefix(entry, "request ") {
			requests = append(requests, entry)
		}
	}
	if len(requests) != 1 || requests[0] != "request sparse_document" {
		t.Fatalf("recovery worker requests = %v, want one sparse_document request", requests)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_embeddings WHERE note_id = ?`, note.ID).Scan(&denseCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_sparse_documents WHERE note_id = ?`, note.ID).Scan(&sparseCount); err != nil {
		t.Fatal(err)
	}
	if denseCount != 1 || sparseCount != 1 {
		t.Fatalf("indexes after recovery = dense %d, sparse %d; want 1 each", denseCount, sparseCount)
	}
}


func TestWorkerRSSReportsRunningProcess(t *testing.T) {
	if _, err := os.Stat("/proc/self/status"); err != nil {
		t.Skip("requires Linux /proc")
	}
	indexer := &Indexer{
		workerPath: fakeWorkerScript(t, nil),
		requestTimeout: 5 * time.Second,
	}
	t.Cleanup(indexer.disposeWorker)
	if _, err := indexer.EmbedTexts([]string{"consulta para medir memória do worker"}); err != nil {
		t.Fatal(err)
	}
	if got := indexer.WorkerRSSMiB(); got <= 0 {
		t.Fatalf("worker RSS = %.2f MiB, want a positive resident-memory measurement", got)
	}
}
