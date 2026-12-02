// Command worker runs the pipeline steps from the Asynq queue.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"github.com/hibiken/asynq"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/app"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/config"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/db"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/media"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/queue"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	if err := db.MigrateUp(cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	objects, _, err := app.Storage(cfg)
	if err != nil {
		return err
	}
	provider, err := app.LLM(cfg)
	if err != nil {
		return err
	}
	infer := inference.New(cfg.InferenceURL)
	ff, err := media.Find()
	if errors.Is(err, media.ErrFFmpegMissing) {
		logger.Warn("ffmpeg not installed: audio goes to ASR as is, and HLS packaging is skipped")
		ff = nil
	}

	client := asynq.NewClient(asynq.RedisClientOpt{Addr: cfg.RedisAddr})
	defer client.Close()

	runner := pipeline.New(pipeline.Deps{
		Repo:         store.NewPostgres(pool),
		Store:        objects,
		Inference:    infer,
		Embedder:     app.Embedder(cfg, infer),
		LLM:          provider,
		FFmpeg:       ff,
		Queue:        queue.Enqueuer{Client: client},
		Logger:       logger,
		WorkDir:      cfg.WorkDir,
		AllowedHosts: cfg.ImportAllowedHosts,
	})

	srv := asynq.NewServer(
		asynq.RedisClientOpt{Addr: cfg.RedisAddr},
		asynq.Config{
			Concurrency:    cfg.WorkerConcurrency, // laptop friendly; ffmpeg and ASR are heavy
			Queues:         queue.Queues,
			RetryDelayFunc: queue.RetryDelay,
			ErrorHandler: asynq.ErrorHandlerFunc(func(_ context.Context, t *asynq.Task, err error) {
				logger.Warn("task failed", "type", t.Type(), "payload", string(t.Payload()), "err", err)
			}),
		},
	)
	mux := asynq.NewServeMux()
	mux.Handle(queue.TypeStep, queue.Handler(runner))

	logger.Info("worker starting", "redis", cfg.RedisAddr, "llm", provider.ID(), "ffmpeg", ff != nil)
	return srv.Run(mux)
}
