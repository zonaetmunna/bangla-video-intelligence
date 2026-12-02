package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("LLM_PROVIDER", "")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.HTTPAddr)
	assert.Equal(t, "fake", cfg.LLMProvider)
	assert.Equal(t, 10*time.Second, cfg.ShutdownTimeout)
}

func TestLoadRejectsBadBool(t *testing.T) {
	t.Setenv("S3_USE_SSL", "maybe")
	_, err := Load()
	assert.Error(t, err)
}

func TestLoadNewSettings(t *testing.T) {
	t.Setenv("IMPORT_ALLOWED_HOSTS", "archive.org, example.edu ,")
	t.Setenv("S3_PUBLIC_ENDPOINT", "cdn.local:9000")
	t.Setenv("S3_PUBLIC_BASE_URL", "")
	t.Setenv("EMBED_MODEL", "")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, []string{"archive.org", "example.edu"}, cfg.ImportAllowedHosts)
	assert.Equal(t, "http://cdn.local:9000/bvi", cfg.S3PublicBaseURL)
	assert.Equal(t, "fake-hash-64", cfg.EmbedModel)
	assert.Equal(t, 10, cfg.AskPerHour)

	t.Setenv("WORKER_CONCURRENCY", "0")
	_, err = Load()
	assert.Error(t, err)
}
