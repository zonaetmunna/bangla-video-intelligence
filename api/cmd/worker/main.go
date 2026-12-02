// Command worker runs the Asynq pipeline steps.
package main

import (
	"log/slog"
	"os"

	"github.com/hibiken/asynq"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("config", "err", err)
		os.Exit(1)
	}

	srv := asynq.NewServer(
		asynq.RedisClientOpt{Addr: cfg.RedisAddr},
		asynq.Config{
			Concurrency: 2, // laptop-friendly; ffmpeg and ASR are heavy
			Queues:      map[string]int{"media": 3, "asr": 2, "ai": 1},
		},
	)
	mux := asynq.NewServeMux()
	// Builder B: register step handlers here, for example mux.HandleFunc("step:asr", ...).

	logger.Info("worker starting", "redis", cfg.RedisAddr)
	if err := srv.Run(mux); err != nil {
		logger.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}
