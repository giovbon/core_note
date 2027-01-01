package semantic

import (
	"encoding/binary"
	"math"
)

func EncodeVector(values []float32) []byte {
	encoded := make([]byte, len(values)*4)
	for index, value := range values {
		binary.LittleEndian.PutUint32(encoded[index*4:], math.Float32bits(value))
	}
	return encoded
}

func DecodeVector(encoded []byte, dimensions int) ([]float32, bool) {
	if dimensions <= 0 {
		return nil, false
	}
	if len(encoded) == dimensions*2 {
		return DecodeVectorFloat16(encoded, dimensions)
	}
	if len(encoded) != dimensions*4 {
		return nil, false
	}
	values := make([]float32, dimensions)
	for index := range values {
		value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[index*4:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, false
		}
		values[index] = value
	}
	return values, true
}

// NormalizeVector returns a unit-length copy suitable for storage and dot-product
// ranking. Float64 accumulation keeps normalization stable for float32 input.
func NormalizeVector(values []float32) ([]float32, bool) {
	if len(values) == 0 {
		return nil, false
	}
	var normSquared float64
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, false
		}
		v := float64(value)
		normSquared += v * v
	}
	if normSquared == 0 || math.IsInf(normSquared, 0) || math.IsNaN(normSquared) {
		return nil, false
	}
	inverseNorm := 1 / math.Sqrt(normSquared)
	normalized := make([]float32, len(values))
	for index, value := range values {
		normalized[index] = float32(float64(value) * inverseNorm)
	}
	return normalized, true
}

// DotProductNormalizedEncoded compares a normalized query with a persisted
// normalized float32 vector without decoding or recomputing either norm.
func DotProductNormalizedEncoded(query []float32, encoded []byte) (float64, bool) {
	if len(query) == 0 {
		return 0, false
	}
	if len(encoded) == len(query)*2 {
		return DotProductNormalizedFloat16Encoded(query, encoded)
	}
	if len(encoded) != len(query)*4 {
		return 0, false
	}
	var dot float64
	for index, queryValue := range query {
		if math.IsNaN(float64(queryValue)) || math.IsInf(float64(queryValue), 0) {
			return 0, false
		}
		value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[index*4:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return 0, false
		}
		dot += float64(queryValue) * float64(value)
	}
	if dot > 1 {
		dot = 1
	} else if dot < -1 {
		dot = -1
	}
	return dot, true
}

func CosineSimilarity(left, right []float32) float64 {
	if len(left) == 0 || len(left) != len(right) {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for index := range left {
		a, b := float64(left[index]), float64(right[index])
		dot += a * b
		leftNorm += a * a
		rightNorm += b * b
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
}

// CosineSimilarityEncoded calculates cosine similarity directly from the
// persisted little-endian float32 representation. It avoids allocating a
// decoded []float32 for every candidate scanned by semantic search.
func CosineSimilarityEncoded(query []float32, encoded []byte) (float64, bool) {
	if len(query) == 0 {
		return 0, false
	}
	if len(encoded) == len(query)*2 {
		return CosineSimilarityFloat16Encoded(query, encoded)
	}
	if len(encoded) != len(query)*4 {
		return 0, false
	}
	var dot, queryNorm, vectorNorm float64
	for index, queryValue := range query {
		if math.IsNaN(float64(queryValue)) || math.IsInf(float64(queryValue), 0) {
			return 0, false
		}
		value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[index*4:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return 0, false
		}
		left, right := float64(queryValue), float64(value)
		dot += left * right
		queryNorm += left * left
		vectorNorm += right * right
	}
	if queryNorm == 0 || vectorNorm == 0 {
		return 0, true
	}
	return dot / (math.Sqrt(queryNorm) * math.Sqrt(vectorNorm)), true
}
