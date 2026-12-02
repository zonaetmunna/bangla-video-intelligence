//go:build integration

// Integration tests for the Postgres store. They need the Docker Postgres (pgvector) from
// docker compose and are not part of `go test ./...`:
//
//	docker compose up -d postgres
//	go test -tags integration ./internal/store/
//
// TEST_DATABASE_URL overrides the default local URL.
package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/db"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
)

func pg(t *testing.T) *Postgres {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://bvi:bvi@localhost:5432/bvi?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, db.MigrateUp(url), "is `docker compose up -d postgres` running?")
	pool, err := db.Open(ctx, url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return NewPostgres(pool)
}

func TestPostgresRepo(t *testing.T) {
	ctx := context.Background()
	p := pg(t)

	key := "it-" + uuid.NewString()
	v, err := p.CreateVideo(ctx, NewVideo{Title: "Integration", Licence: "own", Visibility: "public", IdempotencyKey: &key})
	require.NoError(t, err)
	_, err = p.CreateVideo(ctx, NewVideo{Title: "dup", Licence: "own", IdempotencyKey: &key})
	assert.ErrorIs(t, err, ErrConflict)
	got, err := p.GetVideoByIdempotencyKey(ctx, key)
	require.NoError(t, err)
	assert.Equal(t, v.ID, got.ID)
	_, err = p.GetVideo(ctx, uuid.New())
	assert.ErrorIs(t, err, ErrNotFound)

	d := 30.5
	require.NoError(t, p.SetVideoSource(ctx, v.ID, uuid.NewString(), "src/x.mp4", &d))

	// Jobs: compare-and-set transitions.
	j, err := p.CreateJob(ctx, v.ID, "full", JobConfig{ASRModel: "fake", Chapters: true}, []string{"ingest", "asr"})
	require.NoError(t, err)
	require.Len(t, j.Steps, 2)
	assert.Equal(t, "ingest", j.Steps[0].Name)
	require.NoError(t, p.SetJobState(ctx, j.ID, jobstate.JobQueued, jobstate.JobRunning, nil, nil))
	assert.ErrorIs(t, p.SetJobState(ctx, j.ID, jobstate.JobQueued, jobstate.JobRunning, nil, nil), ErrConflict)
	now := time.Now()
	require.NoError(t, p.SetStep(ctx, j.ID, "ingest", StepUpdate{From: jobstate.StepPending, To: jobstate.StepRunning, Key: "k", Attempts: 1, StartedAt: &now}))
	active, err := p.ActiveJob(ctx, v.ID)
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.Equal(t, jobstate.StepRunning, active.Step("ingest").State)
	assert.True(t, active.Config.Chapters)

	// Artifacts: first write wins.
	sk := "step-" + uuid.NewString()
	require.NoError(t, p.PutArtifact(ctx, Artifact{StepKey: sk, ObjectKey: "a", Bytes: 1, Meta: []byte(`{"x":1}`)}))
	require.NoError(t, p.PutArtifact(ctx, Artifact{StepKey: sk, ObjectKey: "b"}))
	a, err := p.GetArtifact(ctx, sk)
	require.NoError(t, err)
	assert.Equal(t, "a", a.ObjectKey)

	// Transcripts: versions and current pointer.
	texts := []string{"আজকে আমরা loop শিখব", "for loop একই কাজ বারবার করে", "array হলো মানের তালিকা"}
	var segs []artifact.Segment
	for i, tx := range texts {
		c := 0.9
		segs = append(segs, artifact.Segment{Idx: i, StartS: float64(i * 5), EndS: float64(i*5 + 5), Text: tx,
			TextNorm: normalize.Strict(tx), Lang: "mixed", Confidence: &c, Words: []artifact.Word{{W: "x", StartS: 0, EndS: 1}}})
	}
	t1, err := p.SaveTranscript(ctx, NewTranscript{VideoID: v.ID, Language: "bn", Source: "asr", DurationS: 15, Segments: segs})
	require.NoError(t, err)
	t2, err := p.SaveTranscript(ctx, NewTranscript{VideoID: v.ID, Language: "bn", Source: "asr", DurationS: 15, Segments: segs})
	require.NoError(t, err)
	assert.Equal(t, t1.Version+1, t2.Version)
	cur, err := p.CurrentTranscript(ctx, v.ID, "bn")
	require.NoError(t, err)
	assert.Equal(t, t2.ID, cur.ID)
	require.Len(t, cur.Segments, 3)
	assert.InDelta(t, 0.9, *cur.Segments[0].Confidence, 1e-6)
	require.NoError(t, p.SetTranscriptVTT(ctx, cur.ID, "vtt/x/bn.v2.vtt"))
	langs, err := p.SubtitleLangs(ctx, v.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"bn"}, langs)

	// Chunks with zero-padded fake vectors.
	var chunks []Chunk
	for i, s := range segs {
		chunks = append(chunks, Chunk{Idx: i, StartS: s.StartS, EndS: s.EndS, Text: s.Text, TextNorm: s.TextNorm, Lang: "mixed",
			SegStart: i, SegEnd: i, Embedding: embed.FakeHash64(s.Text), EmbedModel: embed.FakeModel})
	}
	require.NoError(t, p.ReplaceChunks(ctx, cur, chunks))
	back, err := p.ListChunks(ctx, cur.ID)
	require.NoError(t, err)
	require.Len(t, back, 3)
	assert.Len(t, back[0].Embedding, embed.FakeDim)
	assert.InDelta(t, chunks[0].Embedding[5], back[0].Embedding[5], 1e-6)

	// Search: full-text, trigram and vector.
	f := SearchFilter{Query: "loop", VideoID: &v.ID, Limit: 10}
	hits, err := p.SearchSegmentsText(ctx, f)
	require.NoError(t, err)
	assert.Len(t, hits, 2)
	f.Query = "তালিকা"
	hits, err = p.SearchChunksText(ctx, f)
	require.NoError(t, err)
	require.NotEmpty(t, hits)
	assert.Equal(t, 2, hits[0].ChunkIdx)
	hits, err = p.SearchChunksVector(ctx, f, embed.FakeHash64(texts[1]), embed.FakeModel)
	require.NoError(t, err)
	require.Len(t, hits, 3)
	assert.Equal(t, 1, hits[0].ChunkIdx)
	assert.InDelta(t, 1.0, hits[0].Score, 1e-5)

	// Chapters and quiz.
	title := "Loop"
	require.NoError(t, p.ReplaceChapters(ctx, v.ID, ChapterSet{TranscriptVersion: cur.Version, Model: "fake",
		Chapters: []artifact.Chapter{{Idx: 0, StartS: 0, EndS: 15, TitleBn: "লুপ", TitleEn: &title}}}))
	cs, err := p.GetChapters(ctx, v.ID)
	require.NoError(t, err)
	assert.Equal(t, "fake", cs.Model)
	ch := 0
	require.NoError(t, p.ReplaceQuiz(ctx, v.ID, QuizSet{TranscriptVersion: cur.Version, Model: "fake", Questions: []artifact.Question{
		{ID: "q1", ChapterIdx: &ch, Question: "?", Lang: "bn", Options: []string{"a", "b"}, AnswerIdx: 1, Source: artifact.TimeSpan{StartS: 0, EndS: 5}}}}))
	qs, err := p.GetQuiz(ctx, v.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, qs.Questions[0].Options)

	require.NoError(t, p.LogQA(ctx, QALog{VideoID: v.ID, Question: "q", Answer: "a", Model: "fake"}))
	list, err := p.ListVideos(ctx, time.Now().Add(time.Hour), 5, false)
	require.NoError(t, err)
	assert.NotEmpty(t, list)
}
