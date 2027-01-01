package semantic

import (
	"encoding/binary"
	"math"
)

// EncodeVectorFloat16 encodes a vector as little-endian IEEE 754 binary16.
// It is an experimental compact representation; the existing persisted
// float32 format remains unchanged until real-model ranking tests justify it.
// The scorer is currently exercised only by fidelity tests and benchmarks; no
// production search or recommendation path reads FP16 vectors from SQLite.
func EncodeVectorFloat16(values []float32) ([]byte, bool) {
	if len(values) == 0 {
		return nil, false
	}
	encoded := make([]byte, len(values)*2)
	for index, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, false
		}
		half := float32ToFloat16Bits(value)
		// Reject values that overflow binary16 to infinity.
		if half&0x7c00 == 0x7c00 {
			return nil, false
		}
		binary.LittleEndian.PutUint16(encoded[index*2:], half)
	}
	return encoded, true
}

// DecodeVectorFloat16 decodes a little-endian IEEE 754 binary16 vector.
func DecodeVectorFloat16(encoded []byte, dimensions int) ([]float32, bool) {
	if dimensions <= 0 || len(encoded) != dimensions*2 {
		return nil, false
	}
	values := make([]float32, dimensions)
	for index := range values {
		value := float16BitsToFloat32(binary.LittleEndian.Uint16(encoded[index*2:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, false
		}
		values[index] = value
	}
	return values, true
}

// DotProductNormalizedFloat16Encoded scores a normalized query against a
// quantized, approximately unit-length vector without allocating a decoded slice.
// It mirrors DotProductNormalizedEncoded for hybrid-search evaluation; production
// search continues to use the persisted float32 representation.
func DotProductNormalizedFloat16Encoded(query []float32, encoded []byte) (float64, bool) {
	if len(query) == 0 || len(encoded) != len(query)*2 {
		return 0, false
	}
	var dot float64
	for index, queryValue := range query {
		if math.IsNaN(float64(queryValue)) || math.IsInf(float64(queryValue), 0) {
			return 0, false
		}
		value := float16BitsToFloat32(binary.LittleEndian.Uint16(encoded[index*2:]))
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

// CosineSimilarityFloat16Encoded computes cosine similarity without allocating
// a decoded vector. It normalizes the decoded half-precision values during
// scoring, compensating for the small norm change introduced by quantization.
func CosineSimilarityFloat16Encoded(left []float32, encoded []byte) (float64, bool) {
	if len(left) == 0 || len(encoded) != len(left)*2 {
		return 0, false
	}
	var dot, leftNorm, rightNorm float64
	for index, leftValue := range left {
		if math.IsNaN(float64(leftValue)) || math.IsInf(float64(leftValue), 0) {
			return 0, false
		}
		rightValue := float16BitsToFloat32(binary.LittleEndian.Uint16(encoded[index*2:]))
		if math.IsNaN(float64(rightValue)) || math.IsInf(float64(rightValue), 0) {
			return 0, false
		}
		a, b := float64(leftValue), float64(rightValue)
		dot += a * b
		leftNorm += a * a
		rightNorm += b * b
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0, true
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm)), true
}

func float32ToFloat16Bits(value float32) uint16 {
	bits := math.Float32bits(value)
	sign := uint16((bits >> 16) & 0x8000)
	exponent := int((bits >> 23) & 0xff)
	mantissa := bits & 0x7fffff

	if exponent == 0xff {
		return sign | 0x7c00 | uint16(mantissa>>13)
	}

	halfExponent := exponent - 127 + 15
	switch {
	case halfExponent >= 31:
		return sign | 0x7c00
	case halfExponent <= 0:
		if halfExponent < -10 {
			return sign
		}
		mantissa |= 0x800000
		rounded := roundShiftRightEven(mantissa, uint(14-halfExponent))
		return sign | uint16(rounded)
	default:
		rounded := roundShiftRightEven(mantissa, 13)
		if rounded == 0x400 {
			rounded = 0
			halfExponent++
			if halfExponent >= 31 {
				return sign | 0x7c00
			}
		}
		return sign | uint16(halfExponent<<10) | uint16(rounded)
	}
}

func roundShiftRightEven(value uint32, shift uint) uint32 {
	truncated := value >> shift
	mask := (uint32(1) << shift) - 1
	remainder := value & mask
	midpoint := uint32(1) << (shift - 1)
	if remainder > midpoint || (remainder == midpoint && truncated&1 != 0) {
		truncated++
	}
	return truncated
}

func float16BitsToFloat32(value uint16) float32 {
	sign := uint32(value&0x8000) << 16
	exponent := int((value >> 10) & 0x1f)
	mantissa := uint32(value & 0x03ff)

	switch exponent {
	case 0:
		if mantissa == 0 {
			return math.Float32frombits(sign)
		}
		exponent = 1
		for mantissa&0x400 == 0 {
			mantissa <<= 1
			exponent--
		}
		mantissa &= 0x03ff
		exponent += 127 - 15
	case 0x1f:
		exponent = 0xff
	default:
		exponent += 127 - 15
	}

	return math.Float32frombits(sign | uint32(exponent)<<23 | mantissa<<13)
}
