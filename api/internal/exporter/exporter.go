// Package exporter collects videos for the static demo bundle (package demo), either from the
// database (after the pipeline ran) or from a folder of JSON files (for example transcripts
// made once on a free Kaggle GPU). Nothing here needs a server at view time.
package exporter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/aitasks"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/chunk"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/demo"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

// Selection is one video to export and the id it gets in the bundle.
type Selection struct {
	ID   uuid.UUID
	Slug string
}

// ParseSelection reads "uuid=slug,uuid2" (the slug defaults to the UUID).
func ParseSelection(s string) ([]Selection, error) {
	var out []Selection
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		idStr, slug, _ := strings.Cut(part, "=")
		id, err := uuid.Parse(strings.TrimSpace(idStr))
		if err != nil {
			return nil, fmt.Errorf("bad video id %q: %w", idStr, err)
		}
		if slug = strings.TrimSpace(slug); slug == "" {
			slug = id.String()
		}
		if !artifact.VideoIDPattern.MatchString(slug) {
			return nil, fmt.Errorf("slug %q must match %s", slug, artifact.VideoIDPattern)
		}
		out = append(out, Selection{ID: id, Slug: slug})
	}
	return out, nil
}

// PublicVideos selects every public video with a ready (or partly ready) status.
func PublicVideos(ctx context.Context, repo store.Repo) ([]Selection, error) {
	var out []Selection
	before := time.Now().Add(time.Hour)
	for {
		page, err := repo.ListVideos(ctx, before, 100, false)
		if err != nil {
			return nil, err
		}
		for _, v := range page {
			if v.Status == store.VideoReady || v.Status == store.VideoReadyPartial {
				out = append(out, Selection{ID: v.ID, Slug: v.ID.String()})
			}
		}
		if len(page) < 100 {
			return out, nil
		}
		before = page[len(page)-1].CreatedAt
	}
}

// FromDB loads the selected videos from the database.
func FromDB(ctx context.Context, repo store.Repo, objects storage.Store, sel []Selection) ([]demo.Video, error) {
	var out []demo.Video
	for _, s := range sel {
		v, err := repo.GetVideo(ctx, s.ID)
		if err != nil {
			return nil, fmt.Errorf("video %s: %w", s.ID, err)
		}
		dv, err := pipeline.LoadDemoVideo(ctx, repo, objects, v, s.Slug)
		if err != nil {
			return nil, fmt.Errorf("video %s: %w", s.ID, err)
		}
		out = append(out, dv)
	}
	return out, nil
}

// Meta is {slug}/video.json in a source folder.
type Meta struct {
	Title       string   `json:"title"`
	Licence     string   `json:"licence"`
	Attribution string   `json:"attribution"`
	DurationS   *float64 `json:"duration_s"`
	ManifestURL *string  `json:"manifest_url"`
	PosterURL   *string  `json:"poster_url"`
}

// DirOptions controls offline export.
type DirOptions struct {
	LLM            llm.Provider   // generates chapters and quiz when the files are missing (nil: skip)
	Embedder       embed.Embedder // makes chunk vectors (nil: no vectors.bin)
	QuizPerChapter int
	Logf           func(format string, args ...any)
}

// FromDir reads every {slug}/ folder in dir that has video.json and transcript.bn.json.
// Optional files: transcript.en.json, chapters.json, quiz.json.
func FromDir(ctx context.Context, dir string, opt DirOptions) ([]demo.Video, error) {
	if opt.Logf == nil {
		opt.Logf = func(string, ...any) {}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []demo.Video
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		vdir := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(vdir, "transcript.bn.json")); err != nil {
			continue
		}
		v, err := loadDir(ctx, e.Name(), vdir, opt)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no {slug}/transcript.bn.json folders in %s", dir)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Meta.VideoID < out[j].Meta.VideoID })
	return out, nil
}

func loadDir(ctx context.Context, slug, vdir string, opt DirOptions) (demo.Video, error) {
	if !artifact.VideoIDPattern.MatchString(slug) {
		return demo.Video{}, fmt.Errorf("folder name must be a slug (a-z, 0-9, -)")
	}
	var meta Meta
	if err := readJSON(filepath.Join(vdir, "video.json"), &meta); err != nil {
		return demo.Video{}, fmt.Errorf("video.json: %w", err)
	}
	if meta.Title == "" || meta.Licence == "" || meta.Attribution == "" {
		return demo.Video{}, errors.New("video.json needs title, licence and attribution (shown under the player)")
	}
	var bn artifact.Transcript
	if err := readJSON(filepath.Join(vdir, "transcript.bn.json"), &bn); err != nil {
		return demo.Video{}, err
	}
	if err := checkVersion(bn.SchemaVersion); err != nil {
		return demo.Video{}, err
	}
	prepare(&bn)
	resegmented := false
	if _, err := vtt.Build(bn.Segments, vtt.Options{}); err != nil {
		opt.Logf("%s: segments break the subtitle rules (%v); re-segmenting", slug, err)
		bn.Segments = vtt.Resegment(bn.Segments, bn.DurationS)
		prepare(&bn)
		resegmented = true
	}
	if err := artifact.ValidateSegments(bn.Segments); err != nil {
		return demo.Video{}, fmt.Errorf("transcript.bn.json: %w", err)
	}
	duration := bn.DurationS
	if meta.DurationS != nil {
		duration = *meta.DurationS
	}
	v := demo.Video{
		Meta: artifact.IndexVideo{VideoID: slug, Title: meta.Title, DurationS: duration, Licence: meta.Licence,
			Attribution: meta.Attribution, ManifestURL: meta.ManifestURL, PosterURL: meta.PosterURL},
		Transcripts: map[string]artifact.Transcript{"bn": bn},
	}
	if en, ok, err := loadEnglish(vdir, bn, resegmented, slug, opt); err != nil {
		return v, err
	} else if ok {
		v.Transcripts["en"] = en
	}
	if err := loadOrMakeChapters(ctx, vdir, &v, bn, duration, opt); err != nil {
		return v, err
	}
	if err := loadOrMakeQuiz(ctx, vdir, &v, bn, opt); err != nil {
		return v, err
	}
	return v, addChunks(ctx, &v, bn, opt)
}

// prepare fills text_norm and lang and makes idx consecutive.
func prepare(t *artifact.Transcript) {
	for i := range t.Segments {
		s := &t.Segments[i]
		s.Idx = i
		s.Text = normalize.Display(s.Text)
		s.TextNorm = normalize.Strict(s.Text)
		if s.Lang == "" {
			s.Lang = normalize.Lang(s.Text)
		}
	}
	if t.Version == 0 {
		t.Version = 1
	}
	if t.Source == "" {
		t.Source = "asr"
	}
}

func loadEnglish(vdir string, bn artifact.Transcript, resegmented bool, slug string, opt DirOptions) (artifact.Transcript, bool, error) {
	path := filepath.Join(vdir, "transcript.en.json")
	if _, err := os.Stat(path); err != nil {
		return artifact.Transcript{}, false, nil
	}
	if resegmented {
		opt.Logf("%s: transcript.en.json skipped because the Bangla lines were re-segmented", slug)
		return artifact.Transcript{}, false, nil
	}
	var en artifact.Transcript
	if err := readJSON(path, &en); err != nil {
		return en, false, err
	}
	if err := checkVersion(en.SchemaVersion); err != nil {
		return en, false, err
	}
	if len(en.Segments) != len(bn.Segments) {
		return en, false, fmt.Errorf("transcript.en.json has %d segments, the Bangla one has %d", len(en.Segments), len(bn.Segments))
	}
	for i := range en.Segments {
		s := &en.Segments[i]
		s.Idx, s.StartS, s.EndS = i, bn.Segments[i].StartS, bn.Segments[i].EndS
		s.Text = vtt.Fit(s.Text)
		s.TextNorm = normalize.Strict(s.Text)
		s.Lang = "en"
	}
	if en.Source == "" {
		en.Source = "translation"
	}
	return en, true, nil
}

func loadOrMakeChapters(ctx context.Context, vdir string, v *demo.Video, bn artifact.Transcript, duration float64, opt DirOptions) error {
	path := filepath.Join(vdir, "chapters.json")
	if _, err := os.Stat(path); err == nil {
		var c artifact.Chapters
		if err := readJSON(path, &c); err != nil {
			return err
		}
		if err := artifact.ValidateChapters(c.Chapters); err != nil {
			return fmt.Errorf("chapters.json: %w", err)
		}
		v.Chapters = &c
		return nil
	}
	if opt.LLM == nil || len(bn.Segments) == 0 {
		return nil
	}
	chs, res, err := aitasks.Chapters(ctx, opt.LLM, bn.Segments, duration)
	if err != nil {
		return fmt.Errorf("chapters: %w", err)
	}
	v.Chapters = &artifact.Chapters{SchemaVersion: artifact.SchemaVersion, TranscriptVersion: bn.Version,
		Model: firstNonEmpty(res.Model, opt.LLM.ID()), Chapters: chs}
	return nil
}

func loadOrMakeQuiz(ctx context.Context, vdir string, v *demo.Video, bn artifact.Transcript, opt DirOptions) error {
	path := filepath.Join(vdir, "quiz.json")
	if _, err := os.Stat(path); err == nil {
		var q artifact.Quiz
		if err := readJSON(path, &q); err != nil {
			return err
		}
		for _, question := range q.Questions {
			if err := artifact.ValidateQuestion(question); err != nil {
				return fmt.Errorf("quiz.json %s: %w", question.ID, err)
			}
		}
		v.Quiz = &q
		return nil
	}
	if opt.LLM == nil || v.Chapters == nil {
		return nil
	}
	per := opt.QuizPerChapter
	if per <= 0 {
		per = 3
	}
	qs, res, err := aitasks.Quiz(ctx, opt.LLM, v.Chapters.Chapters, bn.Segments, per)
	if err != nil {
		return fmt.Errorf("quiz: %w", err)
	}
	v.Quiz = &artifact.Quiz{SchemaVersion: artifact.SchemaVersion, TranscriptVersion: bn.Version,
		Model: firstNonEmpty(res.Model, opt.LLM.ID()), Questions: qs}
	return nil
}

func addChunks(ctx context.Context, v *demo.Video, bn artifact.Transcript, opt DirOptions) error {
	texts := chunk.TextChunks(bn.Segments, chunk.DefaultText)
	var vecs [][]float32
	if opt.Embedder != nil && len(texts) > 0 {
		inputs := make([]string, len(texts))
		for i, c := range texts {
			inputs[i] = c.Text
		}
		var err error
		if vecs, err = opt.Embedder.Embed(ctx, inputs, embed.KindPassage); err != nil {
			return fmt.Errorf("embed: %w", err)
		}
		v.EmbedModel = opt.Embedder.Model()
	}
	for i, c := range texts {
		dc := demo.Chunk{Text: c, Lang: normalize.Lang(c.Text)}
		if vecs != nil {
			dc.Embedding = vecs[i]
		}
		v.Chunks = append(v.Chunks, dc)
	}
	return nil
}

func checkVersion(v string) error {
	if v == "" {
		return nil
	}
	if major, _, _ := strings.Cut(v, "."); major != "1" {
		return fmt.Errorf("schema_version %s is not supported (this code reads 1.x)", v)
	}
	return nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
