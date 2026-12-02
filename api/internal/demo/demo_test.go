package demo

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/chunk"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

func sampleVideo(withVectors bool) Video {
	segs := []artifact.Segment{
		{Idx: 0, StartS: 0, EndS: 3.2, Text: "আজকের ক্লাসে আমরা loop নিয়ে কথা বলব।", Lang: "mixed"},
		{Idx: 1, StartS: 3.4, EndS: 7.9, Text: "প্রথমে দেখি for loop কীভাবে কাজ করে।", Lang: "mixed"},
	}
	v := Video{
		Meta: artifact.IndexVideo{VideoID: "demo-sample", Title: "Sample", DurationS: 7.9, Licence: "own", Attribution: "test"},
		Transcripts: map[string]artifact.Transcript{"bn": {SchemaVersion: "1.0", Language: "bn", Version: 1, Source: "asr",
			DurationS: 7.9, Segments: segs}},
		Chapters: &artifact.Chapters{SchemaVersion: "1.0", TranscriptVersion: 1,
			Chapters: []artifact.Chapter{{Idx: 0, StartS: 0, EndS: 7.9, TitleBn: "লুপ"}}},
	}
	if withVectors {
		v.EmbedModel = embed.FakeModel
		for _, c := range chunk.TextChunks(segs, chunk.DefaultText) {
			v.Chunks = append(v.Chunks, Chunk{Text: c, Embedding: embed.FakeHash64(c.Text)})
		}
	}
	return v
}

func TestWriteBundle(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, Write(dir, []Video{sampleVideo(true)}, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)))

	var idx artifact.SearchIndex
	raw, err := os.ReadFile(filepath.Join(dir, "search-index.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &idx))
	assert.Len(t, idx.Documents, 3) // 2 segments + 1 chunk
	assert.Equal(t, "demo-sample:s1", idx.Documents[1].ID)
	assert.Equal(t, "demo-sample:c0", idx.Documents[2].ID)
	require.NotNil(t, idx.Vectors)
	assert.Equal(t, []string{"demo-sample:c0"}, idx.Vectors.DocIDs)

	bin, err := os.ReadFile(filepath.Join(dir, VectorsFile))
	require.NoError(t, err)
	assert.Len(t, bin, len(idx.Vectors.DocIDs)*idx.Vectors.Dim*4)
	first := math.Float32frombits(binary.LittleEndian.Uint32(bin[:4]))
	assert.InDelta(t, embed.FakeHash64(idx.Documents[2].Text)[0], first, 1e-6)

	sub, err := os.ReadFile(filepath.Join(dir, "demo-sample", "subtitles", "bn.vtt"))
	require.NoError(t, err)
	assert.NoError(t, vtt.Validate(string(sub)))
	assert.NotContains(t, string(sub), "X-TIMESTAMP-MAP")
	for _, f := range []string{"transcript.bn.json", "chapters.json"} {
		_, err := os.Stat(filepath.Join(dir, "demo-sample", f))
		assert.NoError(t, err, f)
	}
}

func TestBuildIndexWithoutVectorsAndBadID(t *testing.T) {
	idx, vecs, err := BuildIndex([]Video{sampleVideo(false)}, time.Now())
	require.NoError(t, err)
	assert.Nil(t, vecs)
	assert.Nil(t, idx.Vectors)
	assert.Contains(t, idx.Documents[0].TextNorm, "loop")
	assert.NotContains(t, idx.Documents[0].TextNorm, "।") // strict form has no punctuation

	bad := sampleVideo(false)
	bad.Meta.VideoID = "Bad ID"
	_, _, err = BuildIndex([]Video{bad}, time.Now())
	assert.Error(t, err)
}
