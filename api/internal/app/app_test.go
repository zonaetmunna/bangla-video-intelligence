package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/config"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
)

func TestWiring(t *testing.T) {
	cfg := config.Config{StorageDir: t.TempDir(), LLMProvider: "fake", EmbedModel: embed.FakeModel}
	s, ping, err := Storage(cfg)
	require.NoError(t, err)
	assert.IsType(t, &storage.FS{}, s)
	assert.NoError(t, ping(context.Background()))

	p, err := LLM(cfg)
	require.NoError(t, err)
	assert.Equal(t, "fake", p.ID())

	assert.IsType(t, embed.Fake{}, Embedder(cfg, nil))
	cfg.EmbedModel = "BAAI/bge-m3"
	e := Embedder(cfg, inference.New("http://x"))
	assert.Equal(t, "BAAI/bge-m3", e.Model())

	cfg.StorageDir = ""
	cfg.S3Endpoint, cfg.S3Bucket = "localhost:9000", "bvi"
	s, _, err = Storage(cfg)
	require.NoError(t, err)
	assert.IsType(t, &storage.S3{}, s)
}
