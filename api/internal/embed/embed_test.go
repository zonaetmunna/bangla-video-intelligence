package embed

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFakeHash64MatchesContract checks the golden vectors shared with Python.
func TestFakeHash64MatchesContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "fakes", "fake-hash-64.json"))
	require.NoError(t, err)
	var golden struct {
		Dim   int `json:"dim"`
		Cases []struct {
			Text   string    `json:"text"`
			First8 []float64 `json:"first8"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &golden))
	require.Equal(t, FakeDim, golden.Dim)
	require.NotEmpty(t, golden.Cases)
	for _, c := range golden.Cases {
		v := FakeHash64(c.Text)
		require.Len(t, v, FakeDim)
		for i, want := range c.First8 {
			assert.InDelta(t, want, float64(v[i]), 2e-6, "text %q value %d", c.Text, i)
		}
		assert.InDelta(t, 1.0, math.Sqrt(Dot(v, v)), 1e-5)
	}
}

func TestFakeEmbedderAndPad(t *testing.T) {
	vecs, err := Fake{}.Embed(context.Background(), []string{"a", "b"}, KindPassage)
	require.NoError(t, err)
	require.Len(t, vecs, 2)
	p := Pad(vecs[0], 1024)
	assert.Len(t, p, 1024)
	assert.InDelta(t, Dot(vecs[0], vecs[1]), Dot(p, Pad(vecs[1], 1024)), 1e-9)
}
