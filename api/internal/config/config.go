// Package config reads service settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds settings shared by the api, worker and export binaries.
type Config struct {
	HTTPAddr     string
	DatabaseURL  string
	RedisAddr    string
	InferenceURL string

	S3Endpoint       string
	S3AccessKey      string
	S3SecretKey      string
	S3Bucket         string
	S3UseSSL         bool
	S3PublicEndpoint string // host:port browsers use for presigned uploads
	S3PublicBaseURL  string // base URL for HLS manifests, for example http://localhost:9000/bvi
	StorageDir       string // when set, objects are stored in this folder instead of MinIO

	AdminToken         string
	ImportAllowedHosts []string
	AskPerHour         int

	LLMProvider   string // fake | ollama | gemini | github | groq | openai_compatible
	LLMBaseURL    string
	LLMModel      string
	LLMAPIKey     string
	LLMReplayMode string // off | record | replay | auto
	LLMReplayDir  string

	EmbedModel        string // fake-hash-64 (in process) or a model the inference service has
	WorkDir           string
	WorkerConcurrency int
	ShutdownTimeout   time.Duration
}

// Load reads the environment. Every value has a safe local default, so tests and
// `go run` work without a .env file. The fake LLM provider is the default.
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:           env("HTTP_ADDR", ":8080"),
		DatabaseURL:        env("DATABASE_URL", "postgres://bvi:bvi@localhost:5432/bvi?sslmode=disable"),
		RedisAddr:          env("REDIS_ADDR", "localhost:6379"),
		InferenceURL:       env("INFERENCE_URL", "http://localhost:8000"),
		S3Endpoint:         env("S3_ENDPOINT", "localhost:9000"),
		S3AccessKey:        env("S3_ACCESS_KEY", "minioadmin"),
		S3SecretKey:        env("S3_SECRET_KEY", "minioadmin"),
		S3Bucket:           env("S3_BUCKET", "bvi"),
		S3PublicEndpoint:   os.Getenv("S3_PUBLIC_ENDPOINT"),
		S3PublicBaseURL:    os.Getenv("S3_PUBLIC_BASE_URL"),
		StorageDir:         os.Getenv("STORAGE_DIR"),
		AdminToken:         os.Getenv("ADMIN_TOKEN"),
		ImportAllowedHosts: list(env("IMPORT_ALLOWED_HOSTS", "archive.org")),
		LLMProvider:        env("LLM_PROVIDER", "fake"),
		LLMBaseURL:         os.Getenv("LLM_BASE_URL"),
		LLMModel:           os.Getenv("LLM_MODEL"),
		LLMAPIKey:          os.Getenv("LLM_API_KEY"),
		LLMReplayMode:      env("LLM_REPLAY_MODE", "off"),
		LLMReplayDir:       env("LLM_REPLAY_DIR", "testdata/llm-replay"),
		EmbedModel:         env("EMBED_MODEL", "fake-hash-64"),
		WorkDir:            os.Getenv("WORK_DIR"),
	}

	var err error
	if cfg.S3UseSSL, err = strconv.ParseBool(env("S3_USE_SSL", "false")); err != nil {
		return Config{}, fmt.Errorf("S3_USE_SSL: %w", err)
	}
	if cfg.ShutdownTimeout, err = time.ParseDuration(env("SHUTDOWN_TIMEOUT", "10s")); err != nil {
		return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT: %w", err)
	}
	if cfg.AskPerHour, err = positiveInt("ASK_RATE_PER_HOUR", 10); err != nil {
		return Config{}, err
	}
	if cfg.WorkerConcurrency, err = positiveInt("WORKER_CONCURRENCY", 2); err != nil {
		return Config{}, err
	}
	if cfg.S3PublicBaseURL == "" {
		host := cfg.S3PublicEndpoint
		if host == "" {
			host = cfg.S3Endpoint
		}
		scheme := "http"
		if cfg.S3UseSSL {
			scheme = "https"
		}
		cfg.S3PublicBaseURL = fmt.Sprintf("%s://%s/%s", scheme, host, cfg.S3Bucket)
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func positiveInt(key string, fallback int) (int, error) {
	n, err := strconv.Atoi(env(key, strconv.Itoa(fallback)))
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s must be a positive number", key)
	}
	return n, nil
}

func list(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
