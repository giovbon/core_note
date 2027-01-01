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
// The nested VectorStorageFormats_50k benchmark compares full SQLite BLOB scans.
func BenchmarkHybridSearchCandidates(b *testing.B) {
	for _, storageFormat := range []struct {
		name string
		fp16 bool
	}{
		{name: "Float32", fp16: false},
		{name: "Float16", fp16: true},
	} {
		storageFormat := storageFormat
		b.Run(storageFormat.name, func(b *testing.B) {
			for _, noteCount := range []int{1_000, 10_000, 50_000} {
				noteCount := noteCount
				b.Run(fmt.Sprintf("Notes_%d", noteCount), func(b *testing.B) {
					db := newHybridSearchBenchmarkDB(b, noteCount, storageFormat.fp16)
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
		})
	}
	b.Run("VectorStorageFormats_50k", func(b *testing.B) {
		const noteCount = 50_000
		const dimensions = 384
		db := newVectorFormatBenchmarkDB(b, noteCount, dimensions)
		defer db.Close()

		query := make([]float32, dimensions)
		for index := range query {
			query[index] = 1
		}
		normalizedQuery, ok := semantic.NormalizeVector(query)
		if !ok {
			b.Fatal("normalize storage benchmark query")
		}

		b.Run("Float32", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(noteCount * dimensions * 4))
			for index := 0; index < b.N; index++ {
				score, err := scanVectorFormatBenchmark(db, 32, normalizedQuery)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkVectorFormatScoreSink = score
			}
		})
		b.Run("Float16", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(noteCount * dimensions * 2))
			for index := 0; index < b.N; index++ {
				score, err := scanVectorFormatBenchmark(db, 16, normalizedQuery)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkVectorFormatScoreSink = score
			}
		})
	})
}

var benchmarkVectorFormatScoreSink float64

func newVectorFormatBenchmarkDB(b *testing.B, noteCount, dimensions int) *sql.DB {
	b.Helper()
	db, err := database.Open(filepath.Join(b.TempDir(), "vector-format-benchmark.sqlite"))
	if err != nil {
		b.Fatalf("open vector-format benchmark database: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`
		CREATE TABLE vector_format_benchmark (
			format INTEGER NOT NULL,
			note_id INTEGER NOT NULL,
			vector BLOB NOT NULL,
			PRIMARY KEY(format, note_id)
		) WITHOUT ROWID
	`); err != nil {
		_ = db.Close()
		b.Fatalf("create vector-format benchmark table: %v", err)
	}

	tx, err := db.Begin()
	if err != nil {
		_ = db.Close()
		b.Fatalf("begin vector-format benchmark seed: %v", err)
	}
	stmt, err := tx.Prepare("INSERT INTO vector_format_benchmark(format, note_id, vector) VALUES(?, ?, ?)")
	if err != nil {
		_ = tx.Rollback()
		_ = db.Close()
		b.Fatalf("prepare vector-format benchmark seed: %v", err)
	}
	for noteID := 0; noteID < noteCount; noteID++ {
		vector := make([]float32, dimensions)
		for dimension := range vector {
			value := ((noteID+1)*(dimension+7))%997 - 498
			vector[dimension] = float32(value) / 497
		}
		normalized, ok := semantic.NormalizeVector(vector)
		if !ok {
			_ = stmt.Close()
			_ = tx.Rollback()
			_ = db.Close()
			b.Fatalf("normalize vector %d", noteID)
		}
		float32Vector := semantic.EncodeVector(normalized)
		float16Vector, ok := semantic.EncodeVectorFloat16(normalized)
		if !ok {
			_ = stmt.Close()
			_ = tx.Rollback()
			_ = db.Close()
			b.Fatalf("encode FP16 vector %d", noteID)
		}
		if _, err := stmt.Exec(32, noteID, float32Vector); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			_ = db.Close()
			b.Fatalf("insert FP32 vector %d: %v", noteID, err)
		}
		if _, err := stmt.Exec(16, noteID, float16Vector); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			_ = db.Close()
			b.Fatalf("insert FP16 vector %d: %v", noteID, err)
		}
	}
	if err := stmt.Close(); err != nil {
		_ = tx.Rollback()
		_ = db.Close()
		b.Fatalf("close vector-format seed statement: %v", err)
	}
	if err := tx.Commit(); err != nil {
		_ = db.Close()
		b.Fatalf("commit vector-format benchmark seed: %v", err)
	}
	return db
}

func scanVectorFormatBenchmark(db *sql.DB, format int, query []float32) (float64, error) {
	rows, err := db.Query(
		"SELECT vector FROM vector_format_benchmark WHERE format = ? ORDER BY note_id",
		format,
	)
	if err != nil {
		return 0, err
	}

	var totalScore float64
	for rows.Next() {
		var encoded sql.RawBytes
		if err := rows.Scan(&encoded); err != nil {
			_ = rows.Close()
			return 0, err
		}
		var score float64
		var valid bool
		if format == 32 {
			score, valid = semantic.DotProductNormalizedEncoded(query, encoded)
		} else {
			score, valid = semantic.DotProductNormalizedFloat16Encoded(query, encoded)
		}
		if !valid {
			_ = rows.Close()
			return 0, fmt.Errorf("invalid vector encountered in %d-bit scan", format)
		}
		totalScore += score
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	return totalScore, nil
}

func newHybridSearchBenchmarkDB(b *testing.B, noteCount int, useFloat16 bool) *sql.DB {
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
	if useFloat16 {
		compact, ok := semantic.EncodeVectorFloat16(vector)
		if !ok {
			_ = db.Close()
			b.Fatal("encode benchmark vector as FP16")
		}
		encodedVector = compact
	}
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
