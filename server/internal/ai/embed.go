// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"errors"
	"math"
)

var errZeroVector = errors.New("ai: the embedding is a zero vector")

// reduce truncates v to dim (0 = keep) and normalises it to length 1; a zero vector is an error.
func reduce(v []float32, dim int) ([]float32, error) {
	if dim > 0 && dim < len(v) {
		v = v[:dim]
	}
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil, errZeroVector
	}
	n := math.Sqrt(sum)
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out, nil
}
