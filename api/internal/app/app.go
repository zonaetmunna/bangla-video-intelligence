// Package app builds the shared parts (storage, LLM, embedder) from the config, so the
// api, worker and export commands wire things the same way.
package app

import (
	"context"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/config"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
)

// Storage returns the object store and a readiness check. STORAGE_DIR selects a local
// folder (no MinIO needed); otherwise MinIO/S3 is used.
func Storage(cfg config.Config) (storage.Store, func(context.Context) error, error) {
	if cfg.StorageDir != "" {
		fs := &storage.FS{Root: cfg.StorageDir}
		return fs, func(context.Context) error { return nil }, nil
	}
	s3, err := storage.NewS3(storage.S3Config{Endpoint: cfg.S3Endpoint, AccessKey: cfg.S3AccessKey,
		SecretKey: cfg.S3SecretKey, Bucket: cfg.S3Bucket, UseSSL: cfg.S3UseSSL,
		PublicEndpoint: cfg.S3PublicEndpoint, PublicBaseURL: cfg.S3PublicBaseURL})
	if err != nil {
		return nil, nil, err
	}
	return s3, s3.Ping, nil
}

// LLM returns the configured provider (fake by default), wrapped in the replay cache.
func LLM(cfg config.Config) (llm.Provider, error) {
	return llm.New(llm.Config{Provider: cfg.LLMProvider, BaseURL: cfg.LLMBaseURL, Model: cfg.LLMModel,
		APIKey: cfg.LLMAPIKey, ReplayMode: cfg.LLMReplayMode, ReplayDir: cfg.LLMReplayDir})
}

// Embedder returns the in-process fake for fake-hash-64, else the inference service.
func Embedder(cfg config.Config, client *inference.Client) embed.Embedder {
	if cfg.EmbedModel == "" || cfg.EmbedModel == embed.FakeModel {
		return embed.Fake{}
	}
	return inference.Embedder{Client: client, ModelName: cfg.EmbedModel}
}
