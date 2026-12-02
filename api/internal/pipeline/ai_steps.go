package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/aitasks"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/chunk"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/demo"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

var (
	errNoSegments = errors.New("the transcript has no segments")
	errNoChapters = errors.New("the video has no chapters (the chapters step failed or was turned off)")
)

func (r *Runner) bnTranscript(ctx context.Context, sc *stepCtx) (store.Transcript, error) {
	t, err := r.current(ctx, sc, "bn")
	if errors.Is(err, store.ErrNotFound) {
		return t, Permanent(errors.New("the video has no Bangla transcript yet"))
	}
	return t, err
}

func (r *Runner) lengthOf(sc *stepCtx, t store.Transcript) float64 {
	return max(durationOf(sc.video), t.DurationS)
}

// --- embed -------------------------------------------------------------------------------

func (r *Runner) keyEmbed(ctx context.Context, sc *stepCtx) (string, error) {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return "", err
	}
	opt := chunk.DefaultText
	return hashKey(digest(t.Segments), Embed, r.Embedder.Model(),
		fmt.Sprintf("%v-%v-%v", opt.MinS, opt.MaxS, opt.OverlapS)), nil
}

func (r *Runner) runEmbed(ctx context.Context, sc *stepCtx, key string) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	texts := chunk.TextChunks(t.Segments, chunk.DefaultText)
	inputs := make([]string, len(texts))
	for i, c := range texts {
		inputs[i] = c.Text
	}
	var vecs [][]float32
	if len(inputs) > 0 {
		if vecs, err = r.Embedder.Embed(ctx, inputs, embed.KindPassage); err != nil {
			return fmt.Errorf("embed: %w", err)
		}
		if len(vecs) != len(inputs) {
			return fmt.Errorf("embed: got %d vectors for %d chunks", len(vecs), len(inputs))
		}
	}
	chunks := make([]store.Chunk, len(texts))
	for i, c := range texts {
		chunks[i] = store.Chunk{Idx: c.Idx, StartS: c.StartS, EndS: c.EndS, Text: c.Text, TextNorm: c.TextNorm,
			Lang: normalize.Lang(c.Text), SegStart: c.SegStart, SegEnd: c.SegEnd, Embedding: vecs[i], EmbedModel: r.Embedder.Model()}
	}
	if err := r.Repo.ReplaceChunks(ctx, t, chunks); err != nil {
		return err
	}
	dim := 0
	if len(vecs) > 0 {
		dim = len(vecs[0])
	}
	return r.putJSON(ctx, storage.StepKey(Embed, key), key, chunks, map[string]any{"model": r.Embedder.Model(), "dim": dim})
}

func (r *Runner) restoreEmbed(ctx context.Context, sc *stepCtx, a store.Artifact) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	var chunks []store.Chunk
	if err := r.readJSON(ctx, a.ObjectKey, &chunks); err != nil {
		return err
	}
	return r.Repo.ReplaceChunks(ctx, t, chunks)
}

// --- chapters ----------------------------------------------------------------------------

func (r *Runner) keyChapters(ctx context.Context, sc *stepCtx) (string, error) {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return "", err
	}
	return hashKey(digest(t.Segments), Chapters, r.LLM.ID(), aitasks.ChaptersPrompt), nil
}

func (r *Runner) runChapters(ctx context.Context, sc *stepCtx, key string) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	if len(t.Segments) == 0 {
		return Permanent(errNoSegments)
	}
	chs, res, err := aitasks.Chapters(ctx, r.LLM, t.Segments, r.lengthOf(sc, t))
	if err != nil {
		return err
	}
	set := store.ChapterSet{TranscriptVersion: t.Version, Model: modelOr(res.Model, r.LLM.ID()), Chapters: chs}
	if err := r.Repo.ReplaceChapters(ctx, sc.video.ID, set); err != nil {
		return err
	}
	return r.putJSON(ctx, storage.StepKey(Chapters, key), key, set, nil)
}

func (r *Runner) restoreChapters(ctx context.Context, sc *stepCtx, a store.Artifact) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	var set store.ChapterSet
	if err := r.readJSON(ctx, a.ObjectKey, &set); err != nil {
		return err
	}
	set.TranscriptVersion = t.Version
	return r.Repo.ReplaceChapters(ctx, sc.video.ID, set)
}

func modelOr(m, fallback string) string {
	if m == "" {
		return fallback
	}
	return m
}

// --- translate ---------------------------------------------------------------------------

func (r *Runner) keyTranslate(ctx context.Context, sc *stepCtx) (string, error) {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return "", err
	}
	return hashKey(digest(t.Segments), Translate, r.LLM.ID(), aitasks.TranslatePrompt), nil
}

func (r *Runner) runTranslate(ctx context.Context, sc *stepCtx, key string) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	if len(t.Segments) == 0 {
		return Permanent(errNoSegments)
	}
	segs, _, err := aitasks.Translate(ctx, r.LLM, t.Segments)
	if err != nil {
		return err
	}
	for i := range segs {
		segs[i].Text = vtt.Fit(segs[i].Text) // English must fit the Bangla cue times
		segs[i].TextNorm = normalize.Strict(segs[i].Text)
	}
	if err := r.applyTranslation(ctx, sc, t, segs); err != nil {
		return err
	}
	return r.putJSON(ctx, storage.StepKey(Translate, key), key, segs, nil)
}

func (r *Runner) applyTranslation(ctx context.Context, sc *stepCtx, bn store.Transcript, segs []artifact.Segment) error {
	if cur, err := r.current(ctx, sc, "en"); err == nil && digest(cur.Segments) == digest(segs) && cur.VTTKey != nil {
		return nil
	}
	en, err := r.Repo.SaveTranscript(ctx, store.NewTranscript{VideoID: sc.video.ID, Language: "en",
		Source: "translation", DurationS: bn.DurationS, Segments: segs})
	if err != nil {
		return err
	}
	objKey, _, err := r.writeVTT(ctx, sc.video.ID.String(), en, true)
	if err != nil {
		return err
	}
	if err := r.Repo.SetTranscriptVTT(ctx, en.ID, objKey); err != nil {
		return err
	}
	return r.writeManifest(ctx, sc) // add the English track to the HLS master playlist
}

func (r *Runner) restoreTranslate(ctx context.Context, sc *stepCtx, a store.Artifact) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	var segs []artifact.Segment
	if err := r.readJSON(ctx, a.ObjectKey, &segs); err != nil {
		return err
	}
	return r.applyTranslation(ctx, sc, t, segs)
}

// --- quiz --------------------------------------------------------------------------------

func (r *Runner) keyQuiz(ctx context.Context, sc *stepCtx) (string, error) {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return "", err
	}
	set, err := r.Repo.GetChapters(ctx, sc.video.ID)
	if errors.Is(err, store.ErrNotFound) {
		return "", Permanent(errNoChapters)
	}
	if err != nil {
		return "", err
	}
	chs, _ := json.Marshal(set.Chapters)
	return hashKey(digest(t.Segments), string(chs), Quiz, r.LLM.ID(), aitasks.QuizPrompt, strconv.Itoa(r.QuizPerChapter)), nil
}

func (r *Runner) runQuiz(ctx context.Context, sc *stepCtx, key string) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	set, err := r.Repo.GetChapters(ctx, sc.video.ID)
	if errors.Is(err, store.ErrNotFound) {
		return Permanent(errNoChapters)
	}
	if err != nil {
		return err
	}
	qs, res, err := aitasks.Quiz(ctx, r.LLM, set.Chapters, t.Segments, r.QuizPerChapter)
	if err != nil {
		return err
	}
	quiz := store.QuizSet{TranscriptVersion: t.Version, Model: modelOr(res.Model, r.LLM.ID()), Questions: qs}
	if err := r.Repo.ReplaceQuiz(ctx, sc.video.ID, quiz); err != nil {
		return err
	}
	return r.putJSON(ctx, storage.StepKey(Quiz, key), key, quiz, nil)
}

func (r *Runner) restoreQuiz(ctx context.Context, sc *stepCtx, a store.Artifact) error {
	t, err := r.bnTranscript(ctx, sc)
	if err != nil {
		return err
	}
	var quiz store.QuizSet
	if err := r.readJSON(ctx, a.ObjectKey, &quiz); err != nil {
		return err
	}
	quiz.TranscriptVersion = t.Version
	return r.Repo.ReplaceQuiz(ctx, sc.video.ID, quiz)
}

// --- index -------------------------------------------------------------------------------

// runIndex writes a per-video search-index.json (+ vectors.bin) in the static demo format.
// Postgres full-text columns are generated, so they need no work here.
func (r *Runner) runIndex(ctx context.Context, sc *stepCtx, _ string) error {
	v, err := LoadDemoVideo(ctx, r.Repo, r.Store, sc.video, sc.video.ID.String())
	if err != nil {
		return err
	}
	idx, vecs, err := demo.BuildIndex([]demo.Video{v}, r.Now())
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("index/%s/v%d", sc.video.ID, r.Now().UnixMilli())
	if vecs != nil {
		if err := storage.PutBytes(ctx, r.Store, prefix+"/"+demo.VectorsFile, vecs, "application/octet-stream"); err != nil {
			return err
		}
	}
	data, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	r.Logger.Info("search index written", "video", sc.video.ID, "key", prefix+"/search-index.json", "documents", len(idx.Documents))
	return storage.PutBytes(ctx, r.Store, prefix+"/search-index.json", data, "application/json")
}
