package semantic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const benchmarkBatchNotes = 12

// BenchmarkEmbeddingPipeline measures the cost of the real Rust worker on an
// equivalent batch of notes. It only runs when the release binary and the
// Hugging Face model cache already exist so tests and CI never download the
// model by accident.
func BenchmarkEmbeddingPipeline(b *testing.B) {
	workerPath := benchmarkWorkerPath(b)
	requestPayload := benchmarkWorkerPayload(b)

	b.Run("OneShotProcess", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(requestPayload)))
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			command := exec.Command(workerPath)
			command.Env = append(os.Environ(), "RAYON_NUM_THREADS=2")
			command.Stdin = bytes.NewReader(requestPayload)
			var stderr bytes.Buffer
			command.Stdout = io.Discard
			command.Stderr = &stderr
			b.StartTimer()
			if err := command.Run(); err != nil {
				b.Fatalf("one-shot worker failed: %v: %s", err, stderr.String())
			}
		}
	})

	b.Run("PersistentWorker", func(b *testing.B) {
		indexer := &Indexer{workerPath: workerPath, requestTimeout: 30 * time.Second}
		b.Cleanup(indexer.disposeWorker)
		if _, err := indexer.workerRequest(requestPayload); err != nil {
			b.Fatalf("warm up worker: %v", err)
		}
		b.ReportAllocs()
		b.SetBytes(int64(len(requestPayload)))
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			response, err := indexer.workerRequest(requestPayload)
			if err != nil {
				b.Fatal(err)
			}
			if len(response) == 0 {
				b.Fatal("empty worker response")
			}
		}
	})

	b.Run("ProcessBatchWithSQLite", func(b *testing.B) {
		db := openIndexerTestDB(b)
		notes := make([]noteSnapshot, 0, benchmarkBatchNotes)
		for i := 0; i < benchmarkBatchNotes; i++ {
			note := noteSnapshot{
				ID:        fmt.Sprintf("benchmark-note-%02d", i),
				Title:     fmt.Sprintf("Synthetic benchmark note %02d", i),
				Type:      "text",
				Content:   strings.Repeat(fmt.Sprintf("synthetic body about embeddings and note %d ", i), 45),
				UpdatedAt: "2026-01-01T00:00:00Z",
			}
			insertIndexerNote(b, db, note)
			notes = append(notes, note)
		}
		indexer := &Indexer{db: db, workerPath: workerPath, requestTimeout: 30 * time.Second}
		b.Cleanup(indexer.disposeWorker)
		if err := indexer.processBatch(notes); err != nil {
			b.Fatalf("warm up processBatch: %v", err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := indexer.processBatch(notes); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func benchmarkWorkerPath(b *testing.B) string {
	b.Helper()
	candidates := []string{}
	if configured := os.Getenv("NOTES_EMBEDDING_WORKER"); configured != "" {
		candidates = append(candidates, configured)
	}
	candidates = append(candidates, filepath.Join("..", "..", "..", "embedding-worker", "target", "release", "notes-embeddings"))
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			absolute, err := filepath.Abs(candidate)
			if err != nil {
				b.Fatal(err)
			}
			if !benchmarkModelCached() {
				b.Skip("embedding model not cached; run the worker once or set HF_HOME before benchmarking")
			}
			return absolute
		}
	}
	b.Skip("embedding worker binary not found; run cargo build --release in embedding-worker")
	return ""
}

func benchmarkModelCached() bool {
	roots := []string{}
	if hfHome := os.Getenv("HF_HOME"); hfHome != "" {
		roots = append(roots, hfHome)
	}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, ".cache", "huggingface"))
	}
	for _, root := range roots {
		matches, err := filepath.Glob(filepath.Join(root, "hub", "models--minishlab--blink-multilingual-64M-int8", "snapshots", "*", "model.safetensors"))
		if err == nil && len(matches) > 0 {
			return true
		}
	}
	return false
}

func benchmarkWorkerPayload(b *testing.B) []byte {
	b.Helper()
	request := workerRequest{Items: make([]workerInput, 0, benchmarkBatchNotes)}
	for i := 0; i < benchmarkBatchNotes; i++ {
		text := fmt.Sprintf("Título: Synthetic note %02d\nTipo: text\n\n", i) +
			strings.Repeat(fmt.Sprintf("This is a benchmark note about embeddings, Rust, SQLite and note %d. ", i), 35)
		request.Items = append(request.Items, workerInput{
			ID:   fmt.Sprintf("benchmark-note-%02d", i),
			Text: truncateUTF8(text, maxInputBytes),
		})
	}
	payload, err := json.Marshal(request)
	if err != nil {
		b.Fatal(err)
	}
	return payload
}
