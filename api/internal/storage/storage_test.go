package storage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFSRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := &FS{Root: t.TempDir(), BaseURL: "http://cdn/x/"}
	require.NoError(t, PutBytes(ctx, s, "vtt/v1/bn.v1.vtt", []byte("WEBVTT"), "text/vtt"))
	b, err := GetBytes(ctx, s, "vtt/v1/bn.v1.vtt")
	require.NoError(t, err)
	assert.Equal(t, "WEBVTT", string(b))
	ok, err := s.Exists(ctx, "nope")
	require.NoError(t, err)
	assert.False(t, ok)
	_, err = s.Get(ctx, "nope")
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = s.Get(ctx, "../etc/passwd")
	assert.Error(t, err)
	assert.Equal(t, "http://cdn/x/hls/a/master.v1.m3u8", s.PublicURL(MasterKey("a", 1)))
}

func TestKeys(t *testing.T) {
	assert.Equal(t, "asr/abc/org_model@rev.json", ASRKey("abc", "org/model@rev"))
	assert.Equal(t, "vtt/v/en.v2.vtt", VTTKey("v", "en", 2))
	assert.Equal(t, "src/abc.mp4", SourceKey("abc", "mp4"))
}

func TestNewS3DoesNotConnect(t *testing.T) {
	s, err := NewS3(S3Config{Endpoint: "localhost:1", AccessKey: "a", SecretKey: "b", Bucket: "bvi",
		PublicEndpoint: "public:9000", PublicBaseURL: "http://public:9000/bvi"})
	require.NoError(t, err)
	u, err := s.PresignPut(context.Background(), "uploads/x/source", 60e9)
	require.NoError(t, err)
	assert.Contains(t, u, "public:9000/bvi/uploads/x/source")
	assert.Equal(t, "http://public:9000/bvi/hls/x/master.v1.m3u8", s.PublicURL("hls/x/master.v1.m3u8"))
}
