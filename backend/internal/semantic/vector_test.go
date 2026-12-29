package semantic

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestCosineSimilarityEncodedMatchesDecodedVector(t *testing.T) {
	query := []float32{1, 2, 3, -4}
	vector := []float32{3, -2, 1, 4}
	encoded := EncodeVector(vector)

	got, valid := CosineSimilarityEncoded(query, encoded)
	if !valid {
		t.Fatal("encoded vector was rejected")
	}
	want := CosineSimilarity(query, vector)
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("encoded cosine = %.15f, want %.15f", got, want)
	}

	if _, valid := CosineSimilarityEncoded(query, encoded[:len(encoded)-1]); valid {
		t.Fatal("accepted an encoded vector with the wrong size")
	}

	nonFinite := append([]byte(nil), encoded...)
	binary.LittleEndian.PutUint32(nonFinite, math.Float32bits(float32(math.NaN())))
	if _, valid := CosineSimilarityEncoded(query, nonFinite); valid {
		t.Fatal("accepted a vector containing NaN")
	}
}

func TestHasExtractableNoteBodyChecksPlainText(t *testing.T) {
	if !HasExtractableNoteBody("text", []byte("  conteúdo da nota \n")) {
		t.Fatal("expected non-empty text note body")
	}
	if HasExtractableNoteBody("text", []byte(" \t\r\n")) {
		t.Fatal("whitespace-only text note should be empty")
	}
	if !HasExtractableNoteBody("code", []byte("package main")) {
		t.Fatal("expected non-empty code note body")
	}
}
