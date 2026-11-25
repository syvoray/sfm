// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package lexical

import (
	"hash/fnv"
	"slices"
)

// K1 is the term-frequency saturation: a term seen tf times weighs tf*(K1+1)/(tf+K1).
const K1 = 1.2

// Vector is a sparse vector with strictly increasing indices.
type Vector struct {
	Indices []uint32
	Values  []float32
}

// Empty reports whether the vector has no dimension. Such a vector never goes to Qdrant.
func (v Vector) Empty() bool { return len(v.Indices) == 0 }

// TermIndex maps a term to its dimension: FNV-1a, 32 bits, over the term's UTF-8 bytes.
func TermIndex(term string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(term)) // writing to a hash never fails
	return h.Sum32()
}

// Document is the vector of an indexed text: saturated term frequency per dimension (terms that
// collide on a dimension add up). Qdrant applies the IDF (modifier idf).
func Document(text string) Vector {
	return vector(text, func(tf int) float32 {
		f := float64(tf)
		return float32(f * (K1 + 1) / (f + K1))
	})
}

// Query is the vector of a query: weight 1 for each distinct dimension.
func Query(text string) Vector {
	return vector(text, func(int) float32 { return 1 })
}

// vector counts the terms of text per dimension and weighs each count; without terms both slices
// are empty.
func vector(text string, weight func(tf int) float32) Vector {
	counts := map[uint32]int{}
	for _, term := range Tokenize(text) {
		counts[TermIndex(term)]++
	}
	v := Vector{Indices: make([]uint32, 0, len(counts)), Values: make([]float32, 0, len(counts))}
	for i := range counts {
		v.Indices = append(v.Indices, i)
	}
	slices.Sort(v.Indices)
	for _, i := range v.Indices {
		v.Values = append(v.Values, weight(counts[i]))
	}
	return v
}
