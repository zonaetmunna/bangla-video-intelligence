// Package demo builds the fully static demo bundle the web app reads (CONTRACTS.md section 8):
//
//	search-index.json, vectors.bin (optional),
//	{video_id}/transcript.bn.json, transcript.en.json, chapters.json, quiz.json,
//	{video_id}/subtitles/bn.vtt, subtitles/en.vtt
package demo

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/chunk"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

// Chunk is one RAG chunk with its optional vector.
type Chunk struct {
	chunk.Text
	Lang      string
	Embedding []float32
}

// Video is everything the bundle needs for one video.
type Video struct {
	Meta        artifact.IndexVideo
	Transcripts map[string]artifact.Transcript // "bn" is required, "en" is optional
	Chapters    *artifact.Chapters
	Quiz        *artifact.Quiz
	Chunks      []Chunk // when empty, chunks are built from the bn segments (no vectors)
	EmbedModel  string
}

// VectorsFile is the name of the binary vectors file.
const VectorsFile = "vectors.bin"

// BuildIndex makes search-index.json and the vectors.bin bytes (nil when no vectors).
// All vectors must come from the same model and have the same size.
func BuildIndex(videos []Video, generatedAt time.Time) (artifact.SearchIndex, []byte, error) {
	idx := artifact.SearchIndex{SchemaVersion: artifact.SchemaVersion, GeneratedAt: generatedAt.UTC(),
		MiniSearch: artifact.DefaultMiniSearch(), Videos: []artifact.IndexVideo{}, Documents: []artifact.IndexDocument{}}
	var vecIDs []string
	var buf bytes.Buffer
	model, dim := "", 0
	for _, v := range videos {
		id := v.Meta.VideoID
		if !artifact.VideoIDPattern.MatchString(id) {
			return idx, nil, fmt.Errorf("video id %q does not match the contract pattern (a-z, 0-9, -)", id)
		}
		bn, ok := v.Transcripts["bn"]
		if !ok {
			return idx, nil, fmt.Errorf("video %s: no bn transcript", id)
		}
		idx.Videos = append(idx.Videos, v.Meta)
		for _, s := range bn.Segments {
			norm := s.TextNorm
			if norm == "" {
				norm = normalize.Strict(s.Text)
			}
			idx.Documents = append(idx.Documents, artifact.IndexDocument{ID: fmt.Sprintf("%s:s%d", id, s.Idx),
				VideoID: id, Kind: artifact.DocSegment, StartS: s.StartS, EndS: s.EndS, Text: s.Text, TextNorm: norm, Lang: s.Lang})
		}
		chunks := v.Chunks
		if len(chunks) == 0 {
			for _, c := range chunk.TextChunks(withNorm(bn.Segments), chunk.DefaultText) {
				chunks = append(chunks, Chunk{Text: c})
			}
		}
		for _, c := range chunks {
			docID := fmt.Sprintf("%s:c%d", id, c.Idx)
			lang := c.Lang
			if lang == "" {
				lang = normalize.Lang(c.Text.Text)
			}
			norm := c.TextNorm
			if norm == "" {
				norm = normalize.Strict(c.Text.Text)
			}
			idx.Documents = append(idx.Documents, artifact.IndexDocument{ID: docID, VideoID: id, Kind: artifact.DocChunk,
				StartS: c.StartS, EndS: c.EndS, Text: c.Text.Text, TextNorm: norm, Lang: lang})
			if len(c.Embedding) == 0 {
				continue
			}
			if model == "" {
				model, dim = v.EmbedModel, len(c.Embedding)
			}
			if v.EmbedModel != model || len(c.Embedding) != dim {
				return idx, nil, fmt.Errorf("video %s: vectors mix models or sizes (%s/%d vs %s/%d)", id, v.EmbedModel, len(c.Embedding), model, dim)
			}
			for _, f := range l2(c.Embedding) {
				_ = binary.Write(&buf, binary.LittleEndian, f)
			}
			vecIDs = append(vecIDs, docID)
		}
	}
	if len(vecIDs) == 0 {
		return idx, nil, nil
	}
	idx.Vectors = &artifact.IndexVectors{Model: model, Dim: dim, DType: "float32", ByteOrder: "little",
		Normalized: true, File: VectorsFile, DocIDs: vecIDs}
	return idx, buf.Bytes(), nil
}

func withNorm(segs []artifact.Segment) []artifact.Segment {
	out := make([]artifact.Segment, len(segs))
	for i, s := range segs {
		if s.TextNorm == "" {
			s.TextNorm = normalize.Strict(s.Text)
		}
		out[i] = s
	}
	return out
}

func l2(v []float32) []float32 {
	var sum float64
	for _, f := range v {
		sum += float64(f) * float64(f)
	}
	n := math.Sqrt(sum)
	if n == 0 {
		return v
	}
	out := make([]float32, len(v))
	for i, f := range v {
		out[i] = float32(float64(f) / n)
	}
	return out
}

// Write writes the whole bundle into dir. Existing files with the same names are replaced.
func Write(dir string, videos []Video, generatedAt time.Time) error {
	sort.SliceStable(videos, func(i, j int) bool { return videos[i].Meta.VideoID < videos[j].Meta.VideoID })
	idx, vecs, err := BuildIndex(videos, generatedAt)
	if err != nil {
		return err
	}
	for _, v := range videos {
		vdir := filepath.Join(dir, v.Meta.VideoID)
		for lang, tr := range v.Transcripts {
			tr.VideoID = v.Meta.VideoID
			if err := writeJSON(filepath.Join(vdir, "transcript."+lang+".json"), tr); err != nil {
				return err
			}
			text, err := vtt.Build(tr.Segments, vtt.Options{})
			if err != nil {
				return fmt.Errorf("video %s %s subtitles: %w", v.Meta.VideoID, lang, err)
			}
			if err := writeFile(filepath.Join(vdir, "subtitles", lang+".vtt"), []byte(text)); err != nil {
				return err
			}
		}
		if v.Chapters != nil {
			c := *v.Chapters
			c.VideoID = v.Meta.VideoID
			if err := writeJSON(filepath.Join(vdir, "chapters.json"), c); err != nil {
				return err
			}
		}
		if v.Quiz != nil {
			q := *v.Quiz
			q.VideoID = v.Meta.VideoID
			if err := writeJSON(filepath.Join(vdir, "quiz.json"), q); err != nil {
				return err
			}
		}
	}
	if vecs != nil {
		if err := writeFile(filepath.Join(dir, VectorsFile), vecs); err != nil {
			return err
		}
	}
	return writeJSON(filepath.Join(dir, "search-index.json"), idx)
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, append(data, '\n'))
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
