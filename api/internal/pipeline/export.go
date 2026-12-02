package pipeline

import (
	"context"
	"errors"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/chunk"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/demo"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// LoadDemoVideo reads everything about one video from the database into the static demo
// shape. slug is the id used in the bundle (the contract allows a short slug or the UUID).
func LoadDemoVideo(ctx context.Context, repo store.Repo, objects storage.Store, v store.Video, slug string) (demo.Video, error) {
	out := demo.Video{Transcripts: map[string]artifact.Transcript{}}
	attribution := ""
	if v.Attribution != nil {
		attribution = *v.Attribution
	}
	out.Meta = artifact.IndexVideo{VideoID: slug, Title: v.Title, Licence: v.Licence, Attribution: attribution}
	if v.ManifestKey != nil && objects != nil {
		if u := objects.PublicURL(*v.ManifestKey); u != "" {
			out.Meta.ManifestURL = &u
		}
	}
	var bn store.Transcript
	for _, lang := range []string{"bn", "en"} {
		t, err := repo.CurrentTranscript(ctx, v.ID, lang)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		if lang == "bn" {
			bn = t
		}
		out.Transcripts[lang] = TranscriptArtifact(slug, t)
	}
	if bn.ID == [16]byte{} {
		return out, errors.New("the video has no Bangla transcript")
	}
	out.Meta.DurationS = max(bn.DurationS, durationOf(v))
	if set, err := repo.GetChapters(ctx, v.ID); err == nil {
		out.Chapters = &artifact.Chapters{SchemaVersion: artifact.SchemaVersion, VideoID: slug,
			TranscriptVersion: set.TranscriptVersion, Model: set.Model, Chapters: set.Chapters}
	} else if !errors.Is(err, store.ErrNotFound) {
		return out, err
	}
	if set, err := repo.GetQuiz(ctx, v.ID); err == nil {
		out.Quiz = &artifact.Quiz{SchemaVersion: artifact.SchemaVersion, VideoID: slug,
			TranscriptVersion: set.TranscriptVersion, Model: set.Model, Questions: set.Questions}
	} else if !errors.Is(err, store.ErrNotFound) {
		return out, err
	}
	chunks, err := repo.ListChunks(ctx, bn.ID)
	if err != nil {
		return out, err
	}
	for _, c := range chunks {
		out.EmbedModel = c.EmbedModel
		out.Chunks = append(out.Chunks, demo.Chunk{
			Text: chunk.Text{Idx: c.Idx, StartS: c.StartS, EndS: c.EndS, Text: c.Text, TextNorm: c.TextNorm,
				SegStart: c.SegStart, SegEnd: c.SegEnd},
			Lang: c.Lang, Embedding: c.Embedding})
	}
	return out, nil
}

// TranscriptArtifact converts a stored transcript to transcript.json.
func TranscriptArtifact(videoID string, t store.Transcript) artifact.Transcript {
	segs := t.Segments
	if segs == nil {
		segs = []artifact.Segment{}
	}
	return artifact.Transcript{SchemaVersion: artifact.SchemaVersion, VideoID: videoID, Language: t.Language,
		Version: t.Version, Source: t.Source, ASRModel: t.ASRModel, DurationS: t.DurationS, CreatedAt: t.CreatedAt.UTC(),
		Segments: segs}
}
