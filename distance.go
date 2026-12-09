package main

import (
	"errors"
	"math"
)

type Metrics struct{ L2, InnerProduct, CosineDistance float64 }

func Compare(a, b []float32) (Metrics, error) {
	if len(a) == 0 || len(a) != len(b) {
		return Metrics{}, errors.New("vectors must have the same non-zero dimensions")
	}
	var dot, normA, normB, squared float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
			return Metrics{}, errors.New("vector components must be finite")
		}
		dot += x * y
		normA += x * x
		normB += y * y
		d := x - y
		squared += d * d
	}
	if normA == 0 || normB == 0 {
		return Metrics{}, errors.New("cosine distance is undefined for a zero vector")
	}
	cosine := dot / math.Sqrt(normA*normB)
	if cosine > 1 {
		cosine = 1
	}
	if cosine < -1 {
		cosine = -1
	}
	return Metrics{L2: math.Sqrt(squared), InnerProduct: dot, CosineDistance: 1 - cosine}, nil
}
