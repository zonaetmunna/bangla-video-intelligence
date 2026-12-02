package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
)

func TestMemoryBasics(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	key := "k-12345678"
	v, err := m.CreateVideo(ctx, NewVideo{Title: "t", Licence: "own", IdempotencyKey: &key})
	require.NoError(t, err)
	_, err = m.CreateVideo(ctx, NewVideo{Title: "t", Licence: "own", IdempotencyKey: &key})
	assert.ErrorIs(t, err, ErrConflict)

	j, err := m.CreateJob(ctx, v.ID, "full", JobConfig{}, []string{"ingest", "asr"})
	require.NoError(t, err)
	assert.ErrorIs(t, m.SetJobState(ctx, j.ID, jobstate.JobRunning, jobstate.JobReady, nil, nil), ErrConflict)
	require.NoError(t, m.SetJobState(ctx, j.ID, jobstate.JobQueued, jobstate.JobRunning, nil, nil))
	active, err := m.ActiveJob(ctx, v.ID)
	require.NoError(t, err)
	require.NotNil(t, active)

	t1, err := m.SaveTranscript(ctx, NewTranscript{VideoID: v.ID, Language: "bn", Segments: []artifact.Segment{{Idx: 0, StartS: 0, EndS: 1, Text: "a"}}})
	require.NoError(t, err)
	t2, err := m.SaveTranscript(ctx, NewTranscript{VideoID: v.ID, Language: "bn"})
	require.NoError(t, err)
	assert.Equal(t, t1.Version+1, t2.Version)
	cur, err := m.CurrentTranscript(ctx, v.ID, "bn")
	require.NoError(t, err)
	assert.Equal(t, t2.ID, cur.ID)
	require.NoError(t, m.SetTranscriptVTT(ctx, t1.ID, "old"))
	langs, _ := m.SubtitleLangs(ctx, v.ID)
	assert.Empty(t, langs, "only the current version counts")

	list, err := m.ListVideos(ctx, time.Now().Add(1e6*time.Hour), 10, false)
	require.NoError(t, err)
	assert.Empty(t, list, "private videos are hidden")
	list, _ = m.ListVideos(ctx, time.Now().Add(1e6*time.Hour), 10, true)
	assert.Len(t, list, 1)
}

func TestMemoryUseClockIsStrictlyIncreasing(t *testing.T) {
	m := NewMemory()
	fixed := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	m.UseClock(func() time.Time { return fixed })
	ctx := context.Background()
	a, err := m.CreateVideo(ctx, NewVideo{Title: "a", Licence: "CC-BY-4.0"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.CreateVideo(ctx, NewVideo{Title: "b", Licence: "CC-BY-4.0"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.CreatedAt.Equal(fixed) || !b.CreatedAt.After(a.CreatedAt) {
		t.Fatalf("times %v, %v", a.CreatedAt, b.CreatedAt)
	}
}
