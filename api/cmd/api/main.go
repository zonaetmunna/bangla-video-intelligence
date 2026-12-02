// Command api serves the BVI HTTP API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hibiken/asynq"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/app"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/config"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/db"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/httpapi"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/queue"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/rag"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/search"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.AdminToken == "" {
		logger.Warn("ADMIN_TOKEN is empty: admin endpoints (upload, process, jobs) are turned off")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := db.MigrateUp(cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := store.NewPostgres(pool)

	objects, storagePing, err := app.Storage(cfg)
	if err != nil {
		return err
	}
	provider, err := app.LLM(cfg)
	if err != nil {
		return err
	}
	embedder := app.Embedder(cfg, inference.New(cfg.InferenceURL))

	client := asynq.NewClient(asynq.RedisClientOpt{Addr: cfg.RedisAddr})
	defer client.Close()

	handler := httpapi.NewRouter(httpapi.Deps{
		Logger: logger,
		Checks: map[string]httpapi.Checker{
			"postgres": pool.Ping,
			"redis":    func(context.Context) error { return client.Ping() },
			"storage":  storagePing,
		},
		Repo:         repo,
		Store:        objects,
		Queue:        queue.Enqueuer{Client: client},
		Search:       &search.Service{Repo: repo, Embedder: embedder, Logger: logger},
		Asker:        &rag.Asker{Repo: repo, Embedder: embedder, LLM: provider, CacheTTL: 24 * time.Hour},
		AdminToken:   cfg.AdminToken,
		AllowedHosts: cfg.ImportAllowedHosts,
		AskLimit:     httpapi.NewRateLimiter(cfg.AskPerHour, time.Hour),
		EmbedModel:   embedder.Model(),
	})
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	errc := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", cfg.HTTPAddr, "llm", provider.ID(), "embed", embedder.Model())
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
