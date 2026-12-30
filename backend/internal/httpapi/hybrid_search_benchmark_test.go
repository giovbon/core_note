package httpapi

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

// BenchmarkHybridSearchCandidates measures the full lexical + semantic
// database/ranking path using a precomputed query vector. It deliberately
// excludes model loading/query embedding so notebook scan and ranking costs
// are visible independently from worker startup.
//
// Run:
// go test -run '^$' -bench '^BenchmarkHybridSearchCandidates$' -benchmem -benchtime=1x ./internal/httpapi
//
// Go reports ns/op, B/op and allocs/op. Seeding is excluded from timing.
func BenchmarkHybridSearchCandidates(b *testing.B) {
	for _, noteCount := range []int{1_000, 10_000, 50_000} {
		noteCount := noteCount
		b.Run(fmt.Sprintf("Notes_%d", noteCount), func(b *testing.B) {
			db := newHybridSearchBenchmarkDB(b, noteCount)
			defer db.Close()

			parsed, err := parseSearchQuery("needle")
			if err != nil {
				b.Fatal(err)
			}
			request := httptest.NewRequest("GET", "/api/search/hybrid?q=needle", nil)
			server := &Server{db: db}
			settings := appSettings{SearchTextWeight: 60, SearchSemanticWeight: 40, HybridSearchSemanticFloorPercent: defaultHybridSearchSemanticFloorPercent}
			queryVector := make([]float32, testEmbeddingDimensions)
			queryVector[0] = 1

			b.ReportAllocs()
			b.ReportMetric(float64(noteCount), "notes")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				results, err := server.hybridSearchCandidates(request, parsed, settings, queryVector, true)
				if err != nil {
					b.Fatal(err)
				}
				if len(results) == 0 {
					b.Fatal("hybrid search returned no candidates")
				}
			}
		})
	}
}

func newHybridSearchBenchmarkDB(b *testing.B, noteCount int) *sql.DB {
	b.Helper()
	db, err := database.Open(filepath.Join(b.TempDir(), "hybrid-search-benchmark.sqlite"))
	if err != nil {
		b.Fatalf("open benchmark database: %v", err)
	}

	tx, err := db.Begin()
	if err != nil {
		_ = db.Close()
		b.Fatalf("begin benchmark seed: %v", err)
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()

	noteStmt, err := tx.Prepare(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES(?, ?, 'text', 'text/plain', ?, ?, ?)
	`)
	if err != nil {
		_ = db.Close()
		b.Fatalf("prepare benchmark notes: %v", err)
	}
	defer noteStmt.Close()

	embeddingStmt, err := tx.Prepare(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES(?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		_ = db.Close()
		b.Fatalf("prepare benchmark embeddings: %v", err)
	}
	defer embeddingStmt.Close()

	timestamp := "2026-01-01T00:00:00Z"
	vector := make([]float32, testEmbeddingDimensions)
	vector[0] = 1
	encodedVector := semantic.EncodeVector(vector)
	for index := 0; index < noteCount; index++ {
		id := fmt.Sprintf("hybrid-note-%06d", index)
		title := fmt.Sprintf("Synthetic note %06d", index)
		content := "A synthetic note about distributed systems, storage and reliable services."
		if index%10 == 0 {
			content += " needle"
		}
		if _, err := noteStmt.Exec(id, title, content, timestamp, timestamp); err != nil {
			_ = db.Close()
			b.Fatalf("insert benchmark note %d: %v", index, err)
		}
		if _, err := embeddingStmt.Exec(id, semantic.ModelID, testEmbeddingDimensions, encodedVector, timestamp, timestamp); err != nil {
			_ = db.Close()
			b.Fatalf("insert benchmark embedding %d: %v", index, err)
		}
	}
	if err := tx.Commit(); err != nil {
		_ = db.Close()
		b.Fatalf("commit benchmark seed: %v", err)
	}
	rollback = false
	return db
}
