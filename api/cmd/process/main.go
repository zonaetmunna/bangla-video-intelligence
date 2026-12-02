// Command process runs the whole pipeline on one local media file, with no Postgres, Redis or
// MinIO, and writes the static demo bundle for the web app (CONTRACTS.md section 8).
//
// It uses an in-memory store, a local folder for objects, and runs the steps in order in this
// process (like the Asynq worker would, without the waiting). ASR goes to the Python inference
// service over HTTP, so this command is also the end-to-end check of the Go <-> Python contract.
//
//	go run ./cmd/process -in lecture.wav -slug my-lecture -title "My lecture" -out /tmp/bundle
//
// Defaults are the zero-cost fakes: ASR model "fake", embeddings "fake-hash-64", LLM "fake".
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/app"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/config"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/demo"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/exporter"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/media"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

type options struct {
	in, slug, title, licence, attribution string
	out, work, inferenceURL               string
	asrModel, embedModel, mediaURLPrefix  string
	embedRemote, noFFmpeg, noAI           bool
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "process: %v\n", err)
		os.Exit(1)
	}
}

func parseFlags() (options, error) {
	var o options
	flag.StringVar(&o.in, "in", "", "local audio or video file (required)")
	flag.StringVar(&o.slug, "slug", "", "video id in the bundle: a-z, 0-9 and - (required)")
	flag.StringVar(&o.title, "title", "", "video title (default: the slug)")
	flag.StringVar(&o.licence, "licence", "CC-BY-4.0", "licence of the video")
	flag.StringVar(&o.attribution, "attribution", "", "attribution line")
	flag.StringVar(&o.out, "out", "", "bundle folder to write (required)")
	flag.StringVar(&o.work, "work", "", "folder for objects and temp files (default: a new temp folder)")
	flag.StringVar(&o.inferenceURL, "inference", "", "inference service URL (default: INFERENCE_URL)")
	flag.StringVar(&o.asrModel, "asr-model", "fake", "ASR model id sent to the inference service")
	flag.StringVar(&o.embedModel, "embed", "", "embedding model (default: EMBED_MODEL, then fake-hash-64)")
	flag.BoolVar(&o.embedRemote, "embed-remote", false, "embed through the inference service even for fake-hash-64")
	flag.BoolVar(&o.noFFmpeg, "no-ffmpeg", false, "act as if ffmpeg were not installed")
	flag.BoolVar(&o.noAI, "no-ai", false, "skip chapters, translation and quiz")
	flag.StringVar(&o.mediaURLPrefix, "media-url-prefix", "demo",
		"site path of the bundle folder, used for manifest_url when HLS is made")
	flag.Parse()
	switch {
	case o.in == "" || o.slug == "" || o.out == "":
		flag.Usage()
		return o, errors.New("-in, -slug and -out are required")
	case !isSlug(o.slug):
		return o, fmt.Errorf("slug %q must match ^[a-z0-9][a-z0-9-]{0,63}$", o.slug)
	}
	if o.title == "" {
		o.title = o.slug
	}
	return o, nil
}

func run() error {
	o, err := parseFlags()
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if o.inferenceURL == "" {
		o.inferenceURL = cfg.InferenceURL
	}
	if o.embedModel == "" {
		o.embedModel = cfg.EmbedModel
	}
	if o.embedModel == "" {
		o.embedModel = embed.FakeModel
	}
	if o.work == "" {
		if o.work, err = os.MkdirTemp("", "bvi-process-*"); err != nil {
			return err
		}
		defer os.RemoveAll(o.work)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx := context.Background()

	client := inference.New(o.inferenceURL)
	health, err := client.Health(ctx)
	if err != nil {
		return fmt.Errorf("inference service at %s is not reachable: %w", o.inferenceURL, err)
	}
	logger.Info("inference service", "url", o.inferenceURL, "asr_models", health.ASRModels, "ffmpeg", health.FFmpeg)

	provider, err := app.LLM(cfg)
	if err != nil {
		return err
	}
	var embedder embed.Embedder = embed.Fake{}
	if o.embedRemote || o.embedModel != embed.FakeModel {
		embedder = inference.Embedder{Client: client, ModelName: o.embedModel}
	}
	var ff *media.FFmpeg
	if !o.noFFmpeg {
		if ff, err = media.Find(); errors.Is(err, media.ErrFFmpegMissing) {
			logger.Warn("ffmpeg not installed: audio goes to ASR as is, and no HLS is made")
			ff = nil
		} else if err != nil {
			return err
		}
	}

	repo := store.NewMemory()
	repo.UseClock(time.Now)
	objects := &storage.FS{Root: filepath.Join(o.work, "objects")}
	q := &syncQueue{}
	runner := pipeline.New(pipeline.Deps{Repo: repo, Store: objects, Inference: client, Embedder: embedder,
		LLM: provider, FFmpeg: ff, Queue: q, Logger: logger, WorkDir: o.work})

	video, err := createVideo(ctx, repo, objects, o)
	if err != nil {
		return err
	}
	jobCfg := store.JobConfig{ASRModel: o.asrModel, EmbedModel: o.embedModel,
		Chapters: !o.noAI, Translate: !o.noAI, Quiz: !o.noAI}
	job, err := repo.CreateJob(ctx, video.ID, pipeline.PipelineFull, jobCfg, pipeline.Steps(pipeline.PipelineFull, jobCfg))
	if err != nil {
		return err
	}
	if err := q.Enqueue(ctx, job.ID, job.Steps[0].Name); err != nil {
		return err
	}
	if err := q.drain(ctx, runner); err != nil {
		return err
	}
	job, err = repo.GetJob(ctx, job.ID)
	if err != nil {
		return err
	}
	for _, s := range job.Steps {
		logger.Info("step", "name", s.Name, "state", s.State, "attempts", s.Attempts)
	}
	if job.State != jobstate.JobReady && job.State != jobstate.JobReadyPartial {
		msg := ""
		if job.Error != nil {
			msg = *job.Error
		}
		return fmt.Errorf("job ended %s: %s", job.State, msg)
	}

	list, err := exporter.FromDB(ctx, repo, objects, []exporter.Selection{{ID: video.ID, Slug: o.slug}})
	if err != nil {
		return err
	}
	video, err = repo.GetVideo(ctx, video.ID)
	if err != nil {
		return err
	}
	if video.ManifestKey != nil {
		u, err := copyHLS(objects.Root, video.ID.String(), *video.ManifestKey, filepath.Join(o.out, o.slug), o)
		if err != nil {
			return err
		}
		list[0].Meta.ManifestURL = &u
	}
	if err := demo.Write(o.out, list, time.Now()); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "job %s: %s. Wrote the bundle for %q to %s\n", job.ID, job.State, o.slug, o.out)
	return nil
}

func createVideo(ctx context.Context, repo store.Repo, objects storage.Store, o options) (store.Video, error) {
	var attribution *string
	if o.attribution != "" {
		attribution = &o.attribution
	}
	v, err := repo.CreateVideo(ctx, store.NewVideo{Title: o.title, Licence: o.licence, Attribution: attribution,
		Visibility: "public"})
	if err != nil {
		return v, err
	}
	f, err := os.Open(o.in)
	if err != nil {
		return v, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return v, err
	}
	if err := objects.Put(ctx, storage.UploadKey(v.ID.String()), f, info.Size(), "application/octet-stream"); err != nil {
		return v, err
	}
	return v, nil
}

// copyHLS copies hls/{video}/ from the object folder into {videoDir}/hls/ and returns the
// site-relative manifest URL.
func copyHLS(objectsRoot, videoID, manifestKey, videoDir string, o options) (string, error) {
	src := filepath.Join(objectsRoot, "hls", videoID)
	dst := filepath.Join(videoDir, "hls")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		return copyFile(p, filepath.Join(dst, rel))
	})
	if err != nil {
		return "", fmt.Errorf("copy HLS files: %w", err)
	}
	name := strings.TrimPrefix(manifestKey, "hls/"+videoID+"/")
	prefix := strings.Trim(o.mediaURLPrefix, "/")
	if prefix != "" {
		prefix += "/"
	}
	return prefix + o.slug + "/hls/" + name, nil
}

func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func isSlug(s string) bool {
	if s == "" || len(s) > 64 || s[0] == '-' {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// syncQueue runs steps in order in this process. Failed steps are retried at once (no backoff)
// up to the step's MaxAttempts, like Asynq would do.
type syncQueue struct{ tasks []task }

type task struct {
	job     uuid.UUID
	step    string
	attempt int
}

func (q *syncQueue) Enqueue(_ context.Context, job uuid.UUID, step string) error {
	q.tasks = append(q.tasks, task{job: job, step: step, attempt: 1})
	return nil
}

func (q *syncQueue) drain(ctx context.Context, r *pipeline.Runner) error {
	for guard := 0; len(q.tasks) > 0; guard++ {
		if guard > 1000 {
			return errors.New("too many step runs; the pipeline seems stuck")
		}
		tk := q.tasks[0]
		q.tasks = q.tasks[1:]
		pol := pipeline.PolicyFor(tk.step)
		err := r.Run(ctx, tk.job, tk.step, pipeline.Attempt{N: tk.attempt, Final: tk.attempt >= pol.MaxAttempts})
		if err == nil {
			continue
		}
		fmt.Fprintf(os.Stderr, "step %s attempt %d: %v\n", tk.step, tk.attempt, err)
		if !errors.Is(err, pipeline.ErrStop) && tk.attempt < pol.MaxAttempts {
			q.tasks = append(q.tasks, task{job: tk.job, step: tk.step, attempt: tk.attempt + 1})
		}
	}
	return nil
}
