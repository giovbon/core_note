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

func TestNormalizeVectorAndNormalizedDotProductMatchCosine(t *testing.T) {
	query := []float32{1, 2, 3, -4}
	vector := []float32{3, -2, 1, 4}
	normalizedQuery, ok := NormalizeVector(query)
	if !ok {
		t.Fatal("query normalization failed")
	}
	normalizedVector, ok := NormalizeVector(vector)
	if !ok {
		t.Fatal("vector normalization failed")
	}
	got, valid := DotProductNormalizedEncoded(normalizedQuery, EncodeVector(normalizedVector))
	if !valid {
		t.Fatal("normalized encoded vector was rejected")
	}
	want := CosineSimilarity(query, vector)
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("normalized dot = %.8f, want %.8f", got, want)
	}
}

func TestNormalizeVectorRejectsZeroAndNonFiniteInput(t *testing.T) {
	for _, input := range [][]float32{{0, 0}, {1, float32(math.NaN())}, {1, float32(math.Inf(1))}} {
		if _, ok := NormalizeVector(input); ok {
			t.Fatalf("NormalizeVector(%v) unexpectedly succeeded", input)
		}
	}
}

func BenchmarkSemanticVectorScoring(b *testing.B) {
	const dimensions = 384
	query := make([]float32, dimensions)
	query[0] = 1
	normalizedQuery, ok := NormalizeVector(query)
	if !ok {
		b.Fatal("normalize query")
	}
	vector := make([]float32, dimensions)
	for i := range vector {
		vector[i] = float32(i+1) / float32(dimensions)
	}
	normalizedVector, ok := NormalizeVector(vector)
	if !ok {
		b.Fatal("normalize vector")
	}
	float32Encoded := EncodeVector(normalizedVector)
	float16Encoded, ok := EncodeVectorFloat16(normalizedVector)
	if !ok {
		b.Fatal("encode float16 vector")
	}

	b.Run("Float32NormalizedDot", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(float32Encoded)))
		for i := 0; i < b.N; i++ {
			if _, valid := DotProductNormalizedEncoded(normalizedQuery, float32Encoded); !valid {
				b.Fatal("float32 vector rejected")
			}
		}
	})
	b.Run("Float16NormalizedDot", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(float16Encoded)))
		for i := 0; i < b.N; i++ {
			if _, valid := DotProductNormalizedFloat16Encoded(normalizedQuery, float16Encoded); !valid {
				b.Fatal("float16 vector rejected")
			}
		}
	})
	b.Run("Float32Cosine", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(float32Encoded)))
		for i := 0; i < b.N; i++ {
			if _, valid := CosineSimilarityEncoded(normalizedQuery, float32Encoded); !valid {
				b.Fatal("float32 vector rejected")
			}
		}
	})
	b.Run("Float16Cosine", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(float16Encoded)))
		for i := 0; i < b.N; i++ {
			if _, valid := CosineSimilarityFloat16Encoded(normalizedQuery, float16Encoded); !valid {
				b.Fatal("float16 vector rejected")
			}
		}
	})
}
