package inference

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
)

func TestTranscribeSendsMultipart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/asr", r.URL.Path)
		require.NoError(t, r.ParseMultipartForm(1<<20))
		assert.Equal(t, "fake", r.FormValue("model"))
		assert.Equal(t, "30.000", r.FormValue("offset_s"))
		f, _, err := r.FormFile("file")
		require.NoError(t, err)
		data, _ := io.ReadAll(f)
		assert.Equal(t, "AUDIO", string(data))
		_, _ = w.Write([]byte(`{"model":"fake","language":"bn","duration_s":7,"segments":[
		 {"idx":0,"start_s":30,"end_s":35,"text":"নমুনা বাক্য 1","lang":"bn","confidence":1.0}]}`))
	}))
	defer srv.Close()

	res, err := New(srv.URL).Transcribe(context.Background(), strings.NewReader("AUDIO"), "a.flac",
		ASROptions{Model: "fake", OffsetS: 30})
	require.NoError(t, err)
	require.Len(t, res.Segments, 1)
	assert.Equal(t, 30.0, res.Segments[0].StartS)
}

func TestProblemAndNotImplemented(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/vad" {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"type":"about:blank","title":"Model unavailable","status":503,"code":"model_unavailable"}`))
	}))
	defer srv.Close()
	c := New(srv.URL)

	_, err := c.VAD(context.Background(), "http://x/a.flac")
	assert.ErrorIs(t, err, ErrNotImplemented)

	_, err = c.Health(context.Background())
	var perr *Error
	require.True(t, errors.As(err, &perr))
	assert.Equal(t, "model_unavailable", perr.Code)
	assert.True(t, perr.Retryable())
}

func TestEmbedderBatches(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Texts []string `json:"texts"`
			Kind  string   `json:"kind"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.Equal(t, "query", req.Kind)
		vecs := make([][]float32, len(req.Texts))
		for i, t := range req.Texts {
			vecs[i] = embed.FakeHash64(t)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "fake-hash-64", "dim": 64, "vectors": vecs})
	}))
	defer srv.Close()

	texts := make([]string, 300)
	for i := range texts {
		texts[i] = strings.Repeat("x", i)
	}
	e := Embedder{Client: New(srv.URL), ModelName: "fake-hash-64"}
	vecs, err := e.Embed(context.Background(), texts, embed.KindQuery)
	require.NoError(t, err)
	assert.Len(t, vecs, 300)
	assert.Equal(t, 3, calls)
	assert.Equal(t, embed.FakeHash64(texts[299]), vecs[299])
}
