package exporter

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/demo"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	b, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, b, 0o644))
}

func TestFromDirWithContractExample(t *testing.T) {
	src := t.TempDir()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "examples", "transcript.bn.json"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(src, "demo-sample"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(src, "demo-sample", "transcript.bn.json"), raw, 0o644))
	writeJSON(t, filepath.Join(src, "demo-sample", "video.json"), Meta{Title: "Sample", Licence: "own", Attribution: "Test text"})
	// A long segment that breaks the cue rules, in a second video: it gets re-segmented.
	writeJSON(t, filepath.Join(src, "long-one", "video.json"), Meta{Title: "Long", Licence: "CC0-1.0", Attribution: "x"})
	writeJSON(t, filepath.Join(src, "long-one", "transcript.bn.json"), artifact.Transcript{SchemaVersion: "1.0",
		Language: "bn", Version: 1, DurationS: 20, Segments: []artifact.Segment{{StartS: 0, EndS: 20,
			Text: "এটি একটি অনেক লম্বা লাইন যা সাবটাইটেলের নিয়ম ভাঙে কারণ এটি সাত সেকেন্ডের বেশি এবং অনেক অক্ষর আছে এখানে আরও কথা"}}})

	var logs []string
	videos, err := FromDir(context.Background(), src, DirOptions{LLM: llm.Fake{}, Embedder: embed.Fake{}, QuizPerChapter: 1,
		Logf: func(f string, a ...any) { logs = append(logs, f) }})
	require.NoError(t, err)
	require.Len(t, videos, 2)
	assert.NotEmpty(t, logs)
	long := videos[1]
	assert.Equal(t, "long-one", long.Meta.VideoID)
	assert.Greater(t, len(long.Transcripts["bn"].Segments), 1)
	sample := videos[0]
	require.NotNil(t, sample.Chapters, "chapters made with the fake LLM")
	require.NotNil(t, sample.Quiz)
	assert.Len(t, sample.Chunks[0].Embedding, embed.FakeDim)

	out := t.TempDir()
	require.NoError(t, demo.Write(out, videos, time.Now()))
	sub, err := os.ReadFile(filepath.Join(out, "long-one", "subtitles", "bn.vtt"))
	require.NoError(t, err)
	assert.NoError(t, vtt.Validate(string(sub)))
	_, err = os.Stat(filepath.Join(out, "vectors.bin"))
	assert.NoError(t, err)
}

func TestFromDirErrors(t *testing.T) {
	_, err := FromDir(context.Background(), t.TempDir(), DirOptions{})
	assert.Error(t, err)

	src := t.TempDir()
	writeJSON(t, filepath.Join(src, "v1x", "transcript.bn.json"), artifact.Transcript{SchemaVersion: "2.0"})
	writeJSON(t, filepath.Join(src, "v1x", "video.json"), Meta{Title: "x", Licence: "own", Attribution: "x"})
	_, err = FromDir(context.Background(), src, DirOptions{})
	assert.ErrorContains(t, err, "schema_version")

	src = t.TempDir()
	writeJSON(t, filepath.Join(src, "nometa", "transcript.bn.json"), artifact.Transcript{SchemaVersion: "1.0"})
	writeJSON(t, filepath.Join(src, "nometa", "video.json"), Meta{Title: "x"})
	_, err = FromDir(context.Background(), src, DirOptions{})
	assert.ErrorContains(t, err, "attribution")
}

func TestParseSelection(t *testing.T) {
	id := uuid.New()
	sel, err := ParseSelection(id.String() + "=loop-lecture, " + uuid.NewString())
	require.NoError(t, err)
	require.Len(t, sel, 2)
	assert.Equal(t, Selection{ID: id, Slug: "loop-lecture"}, sel[0])
	_, err = ParseSelection("nope")
	assert.Error(t, err)
	_, err = ParseSelection(id.String() + "=Bad Slug")
	assert.Error(t, err)
}

func TestFromDBAndPublicVideos(t *testing.T) {
	ctx := context.Background()
	m := store.NewMemory()
	v, err := m.CreateVideo(ctx, store.NewVideo{Title: "T", Licence: "own", Visibility: "public"})
	require.NoError(t, err)
	_, err = m.SaveTranscript(ctx, store.NewTranscript{VideoID: v.ID, Language: "bn", Source: "asr", DurationS: 5,
		Segments: []artifact.Segment{{Idx: 0, StartS: 0, EndS: 4, Text: "আমরা loop শিখি", Lang: "mixed"}}})
	require.NoError(t, err)
	require.NoError(t, m.SetVideoStatus(ctx, v.ID, store.VideoReady))

	sel, err := PublicVideos(ctx, m)
	require.NoError(t, err)
	require.Len(t, sel, 1)
	sel[0].Slug = "my-video"
	videos, err := FromDB(ctx, m, nil, sel)
	require.NoError(t, err)
	require.Len(t, videos, 1)
	assert.Equal(t, "my-video", videos[0].Meta.VideoID)
	assert.Equal(t, "my-video", videos[0].Transcripts["bn"].VideoID)
	require.NoError(t, demo.Write(t.TempDir(), videos, time.Now()))
}
