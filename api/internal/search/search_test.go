package search

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

func TestFuseRRF(t *testing.T) {
	v := uuid.New()
	text := []store.Hit{{VideoID: v, SegmentIdx: 1, StartS: 5}, {VideoID: v, SegmentIdx: 2, StartS: 10}}
	vector := []store.Hit{{VideoID: v, SegmentIdx: 2, StartS: 10}, {VideoID: v, SegmentIdx: 7, StartS: 35}}
	out := Fuse(text, vector, BySegment)
	require.Len(t, out, 3)
	assert.Equal(t, 2, out[0].Hit.SegmentIdx)
	assert.Equal(t, MatchBoth, out[0].Match)
	assert.InDelta(t, 1.0/62+1.0/61, out[0].Score, 1e-12)
	assert.Equal(t, MatchFTS, out[1].Match)
	assert.Equal(t, MatchVector, out[2].Match)
}

func TestSnippet(t *testing.T) {
	assert.Equal(t, "short", Snippet(" short ", 10))
	assert.Equal(t, "one two…", Snippet("one two three four", 10))
	assert.Equal(t, "-12", itoa(-12))
}

type failingEmbedder struct{}

func (failingEmbedder) Model() string { return "x" }
func (failingEmbedder) Embed(context.Context, []string, embed.Kind) ([][]float32, error) {
	return nil, errors.New("inference down")
}

func seed(t *testing.T) (*store.Memory, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	m := store.NewMemory()
	v, err := m.CreateVideo(ctx, store.NewVideo{Title: "t", Licence: "own", Visibility: "public"})
	require.NoError(t, err)
	texts := []string{"আজকে আমরা loop শিখব", "for loop কীভাবে চলে", "array হলো তালিকা"}
	var segs []artifact.Segment
	for i, tx := range texts {
		segs = append(segs, artifact.Segment{Idx: i, StartS: float64(i * 5), EndS: float64(i*5 + 5), Text: tx, TextNorm: normalize.Strict(tx), Lang: "mixed"})
	}
	tr, err := m.SaveTranscript(ctx, store.NewTranscript{VideoID: v.ID, Language: "bn", Source: "asr", DurationS: 15, Segments: segs})
	require.NoError(t, err)
	var chunks []store.Chunk
	for i, s := range segs {
		chunks = append(chunks, store.Chunk{Idx: i, StartS: s.StartS, EndS: s.EndS, Text: s.Text, TextNorm: s.TextNorm,
			SegStart: i, SegEnd: i, Embedding: embed.FakeHash64(s.Text), EmbedModel: embed.FakeModel})
	}
	require.NoError(t, m.ReplaceChunks(ctx, tr, chunks))
	return m, v.ID
}

func TestServiceHybridAndFallback(t *testing.T) {
	m, vid := seed(t)
	s := &Service{Repo: m, Embedder: embed.Fake{}}
	res, err := s.Search(context.Background(), Query{Text: "LOOP", Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, res)
	assert.Equal(t, vid, res[0].VideoID)
	assert.Contains(t, []string{MatchFTS, MatchBoth}, res[0].Match)

	// Exact text of a chunk: the fake embedder gives cosine 1, so it is found by both.
	res, err = s.Search(context.Background(), Query{Text: "array হলো তালিকা", Limit: 1})
	require.NoError(t, err)
	require.Len(t, res, 1)
	assert.Equal(t, MatchBoth, res[0].Match)
	assert.Equal(t, 10.0, res[0].StartS)

	s.Embedder = failingEmbedder{}
	res, err = s.Search(context.Background(), Query{Text: "loop"})
	require.NoError(t, err)
	assert.Len(t, res, 2)

	_, err = s.Search(context.Background(), Query{Text: " ।। "})
	assert.ErrorIs(t, err, ErrEmptyQuery)
}
