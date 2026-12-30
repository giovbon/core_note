package httpapi

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

// BenchmarkCaptureSuggestions measures the full database scan and ranking,
// excluding model inference. Setup is outside the timed section.
func BenchmarkCaptureSuggestions(b *testing.B) {
	for _, size := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			db, err := database.Open(filepath.Join(b.TempDir(), "capture.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			handler := New(db, nil)
			defer handler.Close(context.Background())
			tx, err := db.Begin()
			if err != nil {
				b.Fatal(err)
			}
			defer tx.Rollback()
			vector := make([]float32, testEmbeddingDimensions)
			vector[0] = 1
			blob := semantic.EncodeVector(vector)
			for i := 0; i < size; i++ {
				id := fmt.Sprintf("bench-%d", i)
				_, err = tx.Exec(`INSERT INTO notes(id,title,type,mime,content,document_version,search_content,created_at,updated_at)
					VALUES(?,?,'text','text/plain','benchmark content',1,'benchmark content','2026-01-01','2026-01-01')`, id, id)
				if err != nil {
					b.Fatal(err)
				}
				_, err = tx.Exec(`INSERT INTO note_embeddings(note_id,model_id,dimensions,vector,note_updated_at,embedded_at)
					VALUES(?,?,?,?,?,?)`, id, semantic.ModelID, testEmbeddingDimensions, blob, "2026-01-01", "2026-01-01")
				if err != nil {
					b.Fatal(err)
				}
			}
			if err := tx.Commit(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := handler.server.captureSuggestionsForVector(context.Background(), vector); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
