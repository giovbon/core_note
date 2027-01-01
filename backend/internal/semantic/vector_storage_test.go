package semantic

import (
	"context"
	"fmt"
	"math"
	"testing"
)

func TestDecodeVectorSupportsFloat32AndFloat16(t *testing.T) {
	values := []float32{0.5, -0.25, 0.75, -0.125}
	float32Blob := EncodeVector(values)
	float16Blob, ok := EncodeVectorFloat16(values)
	if !ok {
		t.Fatal("encode FP16 vector")
	}
	for name, blob := range map[string][]byte{
		"float32": float32Blob,
		"float16": float16Blob,
	} {
		t.Run(name, func(t *testing.T) {
			decoded, valid := DecodeVector(blob, len(values))
			if !valid {
				t.Fatal("DecodeVector rejected a valid stored vector")
			}
			for index := range values {
				if math.Abs(float64(decoded[index]-values[index])) > 0.0002 {
					t.Errorf("decoded[%d] = %.8f, want %.8f", index, decoded[index], values[index])
				}
			}
		})
	}
	if _, ok := DecodeVector(float16Blob, len(values)+1); ok {
		t.Fatal("DecodeVector accepted a mismatched FP16 dimension")
	}
}

func TestEncodedScorersSupportMixedVectorFormats(t *testing.T) {
	query, ok := NormalizeVector([]float32{1, 2, 3, -4})
	if !ok {
		t.Fatal("normalize query")
	}
	vector, ok := NormalizeVector([]float32{3, -2, 1, 4})
	if !ok {
		t.Fatal("normalize candidate")
	}
	float32Blob := EncodeVector(vector)
	float16Blob, ok := EncodeVectorFloat16(vector)
	if !ok {
		t.Fatal("encode FP16 candidate")
	}
	float32Dot, valid := DotProductNormalizedEncoded(query, float32Blob)
	if !valid {
		t.Fatal("normalized-dot scorer rejected FP32")
	}
	float16Dot, valid := DotProductNormalizedEncoded(query, float16Blob)
	if !valid {
		t.Fatal("normalized-dot scorer rejected FP16")
	}
	if math.Abs(float32Dot-float16Dot) > 0.0002 {
		t.Fatalf("normalized-dot scores differ: FP32 %.8f, FP16 %.8f", float32Dot, float16Dot)
	}
	float32Cosine, valid := CosineSimilarityEncoded(query, float32Blob)
	if !valid {
		t.Fatal("cosine scorer rejected FP32")
	}
	float16Cosine, valid := CosineSimilarityEncoded(query, float16Blob)
	if !valid {
		t.Fatal("cosine scorer rejected FP16")
	}
	if math.Abs(float32Cosine-float16Cosine) > 0.0002 {
		t.Fatalf("cosine scores differ: FP32 %.8f, FP16 %.8f", float32Cosine, float16Cosine)
	}
	if _, valid := DotProductNormalizedEncoded(query, []byte{0, 1, 2}); valid {
		t.Fatal("normalized-dot scorer accepted an unknown BLOB size")
	}
	if _, valid := CosineSimilarityEncoded(query, []byte{0, 1, 2}); valid {
		t.Fatal("cosine scorer accepted an unknown BLOB size")
	}
}

func TestIndexerCompactsLegacyFloat32EmbeddingsInBatches(t *testing.T) {
	db := openIndexerTestDB(t)
	const legacyCount = legacyEmbeddingCompactionBatchSize + 3
	const updatedAt = "2026-12-31T12:00:00Z"
	vector := []float32{0.6, 0.8}
	float32Blob := EncodeVector(vector)
	for index := 0; index < legacyCount; index++ {
		noteID := fmt.Sprintf("legacy-%04d", index)
		insertIndexerNote(t, db, noteSnapshot{
			ID: noteID, Title: noteID, Type: "text", Content: "conteúdo",
			UpdatedAt: updatedAt,
		})
		if _, err := db.Exec(`
			INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
			VALUES(?, ?, ?, ?, ?, 'original-embedding-time')
		`, noteID, ModelID, len(vector), float32Blob, updatedAt); err != nil {
			t.Fatalf("insert legacy embedding %s: %v", noteID, err)
		}
	}

	insertIndexerNote(t, db, noteSnapshot{
		ID: "already-compact", Title: "compact", Type: "text", Content: "conteúdo",
		UpdatedAt: updatedAt,
	})
	compactBlob, ok := EncodeVectorFloat16(vector)
	if !ok {
		t.Fatal("encode already compact vector")
	}
	if _, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES('already-compact', ?, ?, ?, ?, 'compact-time')
	`, ModelID, len(vector), compactBlob, updatedAt); err != nil {
		t.Fatal(err)
	}

	insertIndexerNote(t, db, noteSnapshot{
		ID: "other-model", Title: "other model", Type: "text", Content: "conteúdo",
		UpdatedAt: updatedAt,
	})
	if _, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES('other-model', 'another/model', ?, ?, ?, 'other-model-time')
	`, len(vector), float32Blob, updatedAt); err != nil {
		t.Fatal(err)
	}

	indexer := &Indexer{db: db}
	cursor := ""
	converted := 0
	for batches := 0; batches < 4; batches++ {
		result, err := indexer.compactLegacyEmbeddingBatch(context.Background(), cursor)
		if err != nil {
			t.Fatalf("compact legacy batch: %v", err)
		}
		converted += result.converted
		cursor = result.nextCursor
		if result.done {
			break
		}
		if batches == 3 {
			t.Fatal("legacy compaction did not finish within expected batches")
		}
	}
	if converted != legacyCount {
		t.Fatalf("converted embeddings = %d, want %d", converted, legacyCount)
	}

	var compactCount int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM note_embeddings
		WHERE model_id = ? AND length(vector) = dimensions * 2
	`, ModelID).Scan(&compactCount); err != nil {
		t.Fatal(err)
	}
	if compactCount != legacyCount+1 {
		t.Fatalf("FP16 embeddings = %d, want %d", compactCount, legacyCount+1)
	}

	var compacted []byte
	var preservedUpdatedAt, preservedEmbeddedAt string
	if err := db.QueryRow(`
		SELECT vector, note_updated_at, embedded_at
		FROM note_embeddings WHERE note_id = 'legacy-0000'
	`).Scan(&compacted, &preservedUpdatedAt, &preservedEmbeddedAt); err != nil {
		t.Fatal(err)
	}
	if len(compacted) != len(vector)*2 {
		t.Fatalf("compacted BLOB size = %d, want %d", len(compacted), len(vector)*2)
	}
	if preservedUpdatedAt != updatedAt || preservedEmbeddedAt != "original-embedding-time" {
		t.Fatalf("compaction changed metadata: updated_at=%q embedded_at=%q", preservedUpdatedAt, preservedEmbeddedAt)
	}
	decoded, valid := DecodeVector(compacted, len(vector))
	if !valid || math.Abs(float64(decoded[0]-vector[0])) > 0.0002 {
		t.Fatalf("compacted vector did not round-trip: %#v valid=%v", decoded, valid)
	}

	var otherModelBlob []byte
	if err := db.QueryRow("SELECT vector FROM note_embeddings WHERE note_id = 'other-model'").Scan(&otherModelBlob); err != nil {
		t.Fatal(err)
	}
	if len(otherModelBlob) != len(float32Blob) {
		t.Fatalf("other-model BLOB size = %d, want %d", len(otherModelBlob), len(float32Blob))
	}
}

func TestIndexerInvalidatesMalformedLegacyEmbeddingForReindex(t *testing.T) {
	db := openIndexerTestDB(t)
	const updatedAt = "2026-12-31T12:00:00Z"
	insertIndexerNote(t, db, noteSnapshot{
		ID: "invalid-legacy", Title: "invalid legacy", Type: "text",
		Content: "texto para reindexar", UpdatedAt: updatedAt,
	})
	invalidBlob := EncodeVector([]float32{float32(math.NaN()), 0})
	if _, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES('invalid-legacy', ?, 2, ?, ?, 'old-time')
	`, ModelID, invalidBlob, updatedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, content, updated_at, is_deleted)
		VALUES('wrong-size-legacy', 'wrong size', 'text', 'texto para reindexar', ?, 0)
	`, updatedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES('wrong-size-legacy', ?, 2, ?, ?, 'old-time')
	`, ModelID, []byte{1, 2, 3}, updatedAt); err != nil {
		t.Fatal(err)
	}

	indexer := &Indexer{db: db}
	result, err := indexer.compactLegacyEmbeddingBatch(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.invalidated != 2 || result.converted != 0 || !result.done {
		t.Fatalf("compaction result = %#v, want two invalidations and completed scan", result)
	}
	var freshness string
	if err := db.QueryRow("SELECT note_updated_at FROM note_embeddings WHERE note_id = 'invalid-legacy'").Scan(&freshness); err != nil {
		t.Fatal(err)
	}
	if freshness != "" {
		t.Fatalf("invalid embedding freshness marker = %q, want empty", freshness)
	}
	pending, err := indexer.pendingBatch()
	if err != nil {
		t.Fatal(err)
	}
	pendingIDs := make(map[string]bool, len(pending))
	for _, note := range pending {
		pendingIDs[note.ID] = true
	}
	if len(pending) != 2 || !pendingIDs["invalid-legacy"] || !pendingIDs["wrong-size-legacy"] {
		t.Fatalf("pending notes = %#v, want both malformed legacy notes queued for reindex", pending)
	}
}
