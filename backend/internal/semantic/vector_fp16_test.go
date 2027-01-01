package semantic

import (
	"math"
	"testing"
)

func TestFloat16VectorRoundTrip(t *testing.T) {
	values := []float32{
		0,
		1,
		-2.5,
		0.333251953125,
		0.00006103515625,          // Smallest positive normal binary16 value.
		0.000000059604644775390625, // Smallest positive subnormal binary16 value.
		65504, // Largest finite binary16 value.
	}
	encoded, ok := EncodeVectorFloat16(values)
	if !ok {
		t.Fatal("finite values were rejected")
	}
	if len(encoded) != len(values)*2 {
		t.Fatalf("encoded size = %d, want %d", len(encoded), len(values)*2)
	}
	decoded, ok := DecodeVectorFloat16(encoded, len(values))
	if !ok {
		t.Fatal("valid binary16 vector was rejected")
	}
	for index := range values {
		tolerance := math.Max(1e-7, math.Abs(float64(values[index]))*0.0005)
		if difference := math.Abs(float64(decoded[index] - values[index])); difference > tolerance {
			t.Errorf("round trip[%d] = %.10g, want %.10g (difference %.3g > %.3g)",
				index, decoded[index], values[index], difference, tolerance)
		}
	}
}

func TestFloat16VectorRejectsInvalidValuesAndDimensions(t *testing.T) {
	for _, values := range [][]float32{
		nil,
		{float32(math.NaN())},
		{float32(math.Inf(1))},
		{70000},
	} {
		if _, ok := EncodeVectorFloat16(values); ok {
			t.Errorf("EncodeVectorFloat16(%v) unexpectedly succeeded", values)
		}
	}
	if _, ok := DecodeVectorFloat16([]byte{0, 0}, 0); ok {
		t.Fatal("accepted zero dimensions")
	}
	if _, ok := DecodeVectorFloat16([]byte{0, 0}, 2); ok {
		t.Fatal("accepted a mismatched vector size")
	}
	if _, ok := DecodeVectorFloat16([]byte{0, 0x7c}, 1); ok {
		t.Fatal("accepted positive infinity")
	}
	if _, ok := DecodeVectorFloat16([]byte{1, 0x7e}, 1); ok {
		t.Fatal("accepted NaN")
	}
}

func TestCosineSimilarityFloat16EncodedMatchesDecodedVector(t *testing.T) {
	left := []float32{1, 2, 3, -4}
	right := []float32{3, -2, 1, 4}
	encoded, ok := EncodeVectorFloat16(right)
	if !ok {
		t.Fatal("encode failed")
	}
	decoded, ok := DecodeVectorFloat16(encoded, len(right))
	if !ok {
		t.Fatal("decode failed")
	}
	got, valid := CosineSimilarityFloat16Encoded(left, encoded)
	if !valid {
		t.Fatal("encoded vector was rejected")
	}
	want := CosineSimilarity(left, decoded)
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("encoded cosine = %.15f, decoded cosine = %.15f", got, want)
	}
	if _, valid := CosineSimilarityFloat16Encoded(left, encoded[:len(encoded)-1]); valid {
		t.Fatal("accepted an encoded vector with the wrong size")
	}
}

func BenchmarkSemanticVectorScoringFormats(b *testing.B) {
	query := make([]float32, testEmbeddingDimensions)
	vector := make([]float32, testEmbeddingDimensions)
	for index := range query {
		query[index] = float32(index%7+1) / 7
		vector[index] = float32(index%11-5) / 11
	}
	normalizedQuery, ok := NormalizeVector(query)
	if !ok {
		b.Fatal("normalize query")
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

	b.Run("Float32", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(float32Encoded)))
		for index := 0; index < b.N; index++ {
			if _, valid := CosineSimilarityEncoded(normalizedQuery, float32Encoded); !valid {
				b.Fatal("float32 vector rejected")
			}
		}
	})
	b.Run("Float16", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(float16Encoded)))
		for index := 0; index < b.N; index++ {
			if _, valid := CosineSimilarityFloat16Encoded(normalizedQuery, float16Encoded); !valid {
				b.Fatal("float16 vector rejected")
			}
		}
	})
}
