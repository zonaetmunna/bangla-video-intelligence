// Package config reads service settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds settings shared by the api and worker binaries.
type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	RedisAddr       string
	InferenceURL    string
	S3Endpoint      string
	S3AccessKey     string
	S3SecretKey     string
	S3Bucket        string
	S3UseSSL        bool
	AdminToken      string
	LLMProvider     string // fake | ollama | gemini | github | groq | openai_compatible
	LLMBaseURL      string
	LLMModel        string
	ShutdownTimeout time.Duration
}

// Load reads the environment. Every value has a safe local default, so tests and
// `go run` work without a .env file. The fake LLM provider is the default.
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:     env("HTTP_ADDR", ":8080"),
		DatabaseURL:  env("DATABASE_URL", "postgres://bvi:bvi@localhost:5432/bvi?sslmode=disable"),
		RedisAddr:    env("REDIS_ADDR", "localhost:6379"),
		InferenceURL: env("INFERENCE_URL", "http://localhost:8000"),
		S3Endpoint:   env("S3_ENDPOINT", "localhost:9000"),
		S3AccessKey:  env("S3_ACCESS_KEY", "minioadmin"),
		S3SecretKey:  env("S3_SECRET_KEY", "minioadmin"),
		S3Bucket:     env("S3_BUCKET", "bvi"),
		AdminToken:   os.Getenv("ADMIN_TOKEN"),
		LLMProvider:  env("LLM_PROVIDER", "fake"),
		LLMBaseURL:   os.Getenv("LLM_BASE_URL"),
		LLMModel:     os.Getenv("LLM_MODEL"),
	}

	useSSL, err := strconv.ParseBool(env("S3_USE_SSL", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("S3_USE_SSL: %w", err)
	}
	cfg.S3UseSSL = useSSL

	timeout, err := time.ParseDuration(env("SHUTDOWN_TIMEOUT", "10s"))
	if err != nil {
		return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT: %w", err)
	}
	cfg.ShutdownTimeout = timeout

	return cfg, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
