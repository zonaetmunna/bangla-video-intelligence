package chunk

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
)

func TestAudioWindowsFallback(t *testing.T) {
	w := AudioWindows(nil, 65)
	require.Len(t, w, 3)
	assert.Equal(t, artifact.TimeSpan{StartS: 60, EndS: 65}, w[2])
	assert.Nil(t, AudioWindows(nil, 0))
}

func TestAudioWindowsMergesRegions(t *testing.T) {
	regions := []artifact.TimeSpan{{StartS: 1, EndS: 8}, {StartS: 9, EndS: 20}, {StartS: 22, EndS: 40}, {StartS: 41, EndS: 100}}
	w := AudioWindows(regions, 120)
	require.NotEmpty(t, w)
	prev := 0.0
	for _, s := range w {
		assert.LessOrEqual(t, s.EndS-s.StartS, AudioMaxS+1e-9)
		assert.GreaterOrEqual(t, s.StartS, prev-1e-9)
		prev = s.EndS
	}
}

func TestTextChunksOverlap(t *testing.T) {
	var segs []artifact.Segment
	for i := 0; i < 60; i++ { // 60 segments of 5 s = 300 s
		segs = append(segs, artifact.Segment{Idx: i, StartS: float64(i * 5), EndS: float64(i*5 + 5),
			Text: fmt.Sprintf("s%d", i), TextNorm: fmt.Sprintf("s%d", i)})
	}
	chunks := TextChunks(segs, DefaultText)
	require.Greater(t, len(chunks), 4)
	for k, c := range chunks {
		assert.Equal(t, k, c.Idx)
		span := c.EndS - c.StartS
		assert.LessOrEqual(t, span, 60.0)
		if k < len(chunks)-1 {
			assert.GreaterOrEqual(t, span, 45.0)
			// Overlap with the next chunk is about 15 s.
			assert.InDelta(t, 15, c.EndS-chunks[k+1].StartS, 5)
		}
	}
	assert.Equal(t, 59, chunks[len(chunks)-1].SegEnd)
}

func TestTextChunksShortAndLongSegment(t *testing.T) {
	segs := []artifact.Segment{{Idx: 0, StartS: 0, EndS: 3, Text: "a"}}
	assert.Len(t, TextChunks(segs, DefaultText), 1)
	segs = []artifact.Segment{{Idx: 0, StartS: 0, EndS: 90, Text: "a"}, {Idx: 1, StartS: 90, EndS: 95, Text: "b"}}
	chunks := TextChunks(segs, DefaultText)
	require.Len(t, chunks, 2)
	assert.Equal(t, 1, chunks[1].SegStart)
	assert.Empty(t, TextChunks(nil, DefaultText))
}
