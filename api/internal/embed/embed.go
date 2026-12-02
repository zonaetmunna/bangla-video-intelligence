// Package embed turns text into dense vectors.
//
// FakeHash64 is the contract's fake embedder (CONTRACTS.md section 6). It needs no model and
// gives the same vectors as the Python service, so Go tests can compute vectors offline.
package embed

import (
	"context"
	"crypto/sha256"
	"math"
)

// Kind tells some models whether the text is a query or a passage.
type Kind string

// Kinds.
const (
	KindQuery   Kind = "query"
	KindPassage Kind = "passage"
)

// FakeModel is the id of the fake embedder.
const FakeModel = "fake-hash-64"

// FakeDim is the size of fake vectors.
const FakeDim = 64

// Embedder returns one L2-normalised vector per text, in the same order.
type Embedder interface {
	Model() string
	Embed(ctx context.Context, texts []string, kind Kind) ([][]float32, error)
}

// FakeHash64 computes the fake-hash-64 vector of text.
func FakeHash64(text string) []float32 {
	a := sha256.Sum256([]byte("0:" + text))
	b := sha256.Sum256([]byte("1:" + text))
	raw := append(a[:], b[:]...)
	vec := make([]float64, FakeDim)
	var sum float64
	for i, by := range raw {
		vec[i] = (float64(by) - 127.5) / 127.5
		sum += vec[i] * vec[i]
	}
	norm := math.Sqrt(sum)
	out := make([]float32, FakeDim)
	for i, v := range vec {
		out[i] = float32(v / norm)
	}
	return out
}

// Fake is an in-process Embedder using FakeHash64.
type Fake struct{}

// Model returns "fake-hash-64".
func (Fake) Model() string { return FakeModel }

// Embed returns fake vectors. The kind is ignored.
func (Fake) Embed(_ context.Context, texts []string, _ Kind) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = FakeHash64(t)
	}
	return out, nil
}

// Dot is the dot product. For L2-normalised vectors it equals cosine similarity.
func Dot(a, b []float32) float64 {
	n := min(len(a), len(b))
	var s float64
	for i := 0; i < n; i++ {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

// Pad returns v padded with zeros to dim (Postgres column size). Padding does not change
// cosine distance. Vectors longer than dim are returned unchanged (the DB rejects them).
func Pad(v []float32, dim int) []float32 {
	if len(v) >= dim {
		return v
	}
	out := make([]float32, dim)
	copy(out, v)
	return out
}
