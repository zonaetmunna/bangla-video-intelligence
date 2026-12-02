package rag

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

func seed(t *testing.T) (*store.Memory, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	m := store.NewMemory()
	v, err := m.CreateVideo(ctx, store.NewVideo{Title: "t", Licence: "own"})
	require.NoError(t, err)
	texts := []string{"আজকে আমরা loop শিখব", "for loop একই কাজ বারবার করে", "array হলো মানের তালিকা"}
	var segs []artifact.Segment
	var chunks []store.Chunk
	for i, tx := range texts {
		s := artifact.Segment{Idx: i, StartS: float64(i * 50), EndS: float64(i*50 + 50), Text: tx, TextNorm: normalize.Strict(tx), Lang: "mixed"}
		segs = append(segs, s)
		chunks = append(chunks, store.Chunk{Idx: i, StartS: s.StartS, EndS: s.EndS, Text: tx, TextNorm: s.TextNorm,
			SegStart: i, SegEnd: i, Embedding: embed.FakeHash64(tx), EmbedModel: embed.FakeModel})
	}
	tr, err := m.SaveTranscript(ctx, store.NewTranscript{VideoID: v.ID, Language: "bn", Source: "asr", DurationS: 150, Segments: segs})
	require.NoError(t, err)
	require.NoError(t, m.ReplaceChunks(ctx, tr, chunks))
	return m, v.ID
}

func TestAskCitesAndStreams(t *testing.T) {
	m, vid := seed(t)
	a := &Asker{Repo: m, Embedder: embed.Fake{}, LLM: llm.Fake{}, CacheTTL: time.Minute}
	var streamed strings.Builder
	ans, err := a.Ask(context.Background(), vid, "array কী?", "bn", func(s string) error {
		streamed.WriteString(s)
		return nil
	})
	require.NoError(t, err)
	assert.False(t, ans.NotFound)
	require.Len(t, ans.Citations, 1)
	assert.Equal(t, 100.0, ans.Citations[0].StartS)
	assert.Equal(t, ans.Answer, streamed.String())
	require.Len(t, m.QA, 1)

	again, err := a.Ask(context.Background(), vid, "  ARRAY কী ", "bn", nil)
	require.NoError(t, err)
	assert.True(t, again.Cached)
}

func TestAskNotFoundWithoutLLMCall(t *testing.T) {
	m, vid := seed(t)
	called := false
	p := llm.Fake{Respond: func(llm.Request) (string, error) { called = true; return "x", nil }}
	a := &Asker{Repo: m, LLM: p}
	ans, err := a.Ask(context.Background(), vid, "রান্নার রেসিপি", "en", nil)
	require.NoError(t, err)
	assert.True(t, ans.NotFound)
	assert.False(t, called)
	assert.Equal(t, "This lecture does not answer that question.", ans.Answer)

	_, err = a.Ask(context.Background(), uuid.New(), "loop", "bn", nil)
	assert.ErrorIs(t, err, ErrNoTranscript)
}

func TestLLMSaysNotFoundIsHidden(t *testing.T) {
	m, vid := seed(t)
	p := llm.Fake{Respond: func(llm.Request) (string, error) { return "NOT_FOUND", nil }}
	var streamed []string
	ans, err := (&Asker{Repo: m, LLM: p}).Ask(context.Background(), vid, "loop", "bn", func(s string) error {
		streamed = append(streamed, s)
		return nil
	})
	require.NoError(t, err)
	assert.True(t, ans.NotFound)
	assert.Equal(t, []string{ans.Answer}, streamed)
}

func TestFinalizeDropsUnknownCitations(t *testing.T) {
	chunks := []contextChunk{{N: 1, Hit: store.Hit{StartS: 0, EndS: 50}, Text: "a"}, {N: 2, Hit: store.Hit{StartS: 50, EndS: 99}, Text: "b"}}
	ans := Finalize("Loop repeats [2][7]. Also [1] and [2] again.", chunks, "en")
	assert.Equal(t, "Loop repeats [2]. Also [1] and [2] again.", ans.Answer)
	require.Len(t, ans.Citations, 2)
	assert.Equal(t, 1, ans.Citations[0].N)
	assert.Equal(t, 50.0, ans.Citations[1].StartS)
}

func TestBuildRequestFormat(t *testing.T) {
	req := BuildRequest("q?", "bn", []contextChunk{{N: 1, Hit: store.Hit{StartS: 1.5, EndS: 9}, Text: "line\nbreak"}})
	assert.Contains(t, req.Messages[1].Content, "[1] (1.500-9.000) line break")
	assert.Equal(t, PromptVersion, req.PromptVersion)
}
