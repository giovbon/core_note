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
		0.00006103515625,           // Smallest positive normal binary16 value.
		0.000000059604644775390625, // Smallest positive subnormal binary16 value.
		65504,                      // Largest finite binary16 value.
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

func TestDotProductNormalizedFloat16EncodedMatchesDecodedVector(t *testing.T) {
	query, ok := NormalizeVector([]float32{1, 2, 3, -4})
	if !ok {
		t.Fatal("normalize query")
	}
	vector, ok := NormalizeVector([]float32{3, -2, 1, 4})
	if !ok {
		t.Fatal("normalize vector")
	}
	encoded, ok := EncodeVectorFloat16(vector)
	if !ok {
		t.Fatal("encode float16 vector")
	}
	decoded, ok := DecodeVectorFloat16(encoded, len(vector))
	if !ok {
		t.Fatal("decode float16 vector")
	}

	got, valid := DotProductNormalizedFloat16Encoded(query, encoded)
	if !valid {
		t.Fatal("encoded vector was rejected")
	}
	var want float64
	for index := range query {
		want += float64(query[index]) * float64(decoded[index])
	}
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("normalized FP16 dot = %.15f, decoded dot = %.15f", got, want)
	}
	if _, valid := DotProductNormalizedFloat16Encoded(query, encoded[:len(encoded)-1]); valid {
		t.Fatal("accepted an encoded vector with the wrong size")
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
