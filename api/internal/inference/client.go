// Package inference is the HTTP client for the Python inference service
// (contracts/openapi/inference.yaml).
package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
)

// ErrNotImplemented is returned when the service answers 501 (for example /vad).
var ErrNotImplemented = errors.New("inference: not implemented")

// Error is a problem+json error from the service.
type Error struct {
	Status int    `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Code   string `json:"code"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("inference: %d %s (%s) %s", e.Status, e.Title, e.Code, e.Detail)
}

// Retryable reports whether trying again later may help (5xx, 429, model_unavailable).
func (e *Error) Retryable() bool {
	return e.Status >= 500 || e.Status == http.StatusTooManyRequests
}

// Client calls the inference service.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New returns a client with a long timeout (CPU ASR is slow).
func New(baseURL string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 60 * time.Minute}}
}

// Health is the /health body.
type Health struct {
	Status      string   `json:"status"`
	Version     string   `json:"version"`
	Device      string   `json:"device"`
	FFmpeg      bool     `json:"ffmpeg"`
	ASRModels   []string `json:"asr_models"`
	EmbedModels []string `json:"embed_models"`
}

// Health calls GET /health.
func (c *Client) Health(ctx context.Context) (Health, error) {
	var h Health
	err := c.do(ctx, http.MethodGet, "/health", nil, "", &h)
	return h, err
}

// ASROptions are the /asr options.
type ASROptions struct {
	Model          string
	Language       string
	BeamSize       int
	WordTimestamps bool
	OffsetS        float64
}

// ASRResult is the /asr body.
type ASRResult struct {
	Model         string             `json:"model"`
	ModelRevision *string            `json:"model_revision"`
	Language      string             `json:"language"`
	DurationS     float64            `json:"duration_s"`
	ProcessingS   float64            `json:"processing_s"`
	RTF           float64            `json:"rtf"`
	Segments      []artifact.Segment `json:"segments"`
}

// Transcribe uploads audio (multipart) to POST /asr.
func (c *Client) Transcribe(ctx context.Context, audio io.Reader, filename string, opt ASROptions) (ASRResult, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fields := map[string]string{
		"model":           orDefault(opt.Model, "fake"),
		"language":        orDefault(opt.Language, "bn"),
		"word_timestamps": strconv.FormatBool(opt.WordTimestamps),
		"offset_s":        strconv.FormatFloat(opt.OffsetS, 'f', 3, 64),
	}
	if opt.BeamSize > 0 {
		fields["beam_size"] = strconv.Itoa(opt.BeamSize)
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			return ASRResult{}, err
		}
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return ASRResult{}, err
	}
	if _, err := io.Copy(fw, audio); err != nil {
		return ASRResult{}, fmt.Errorf("read audio: %w", err)
	}
	if err := mw.Close(); err != nil {
		return ASRResult{}, err
	}
	var res ASRResult
	err = c.do(ctx, http.MethodPost, "/asr", &body, mw.FormDataContentType(), &res)
	return res, err
}

// VAD calls POST /vad. It returns ErrNotImplemented on 501.
func (c *Client) VAD(ctx context.Context, audioURL string) ([]artifact.TimeSpan, error) {
	payload, _ := json.Marshal(map[string]any{"audio_url": audioURL})
	var res struct {
		Regions []artifact.TimeSpan `json:"regions"`
	}
	err := c.do(ctx, http.MethodPost, "/vad", bytes.NewReader(payload), "application/json", &res)
	return res.Regions, err
}

// EmbedResult is the /embed body.
type EmbedResult struct {
	Model   string      `json:"model"`
	Dim     int         `json:"dim"`
	Vectors [][]float32 `json:"vectors"`
}

// MaxEmbedBatch is the service limit per request.
const MaxEmbedBatch = 128

// EmbedBatch calls POST /embed once (at most 128 texts).
func (c *Client) EmbedBatch(ctx context.Context, model string, texts []string, kind embed.Kind) (EmbedResult, error) {
	payload, err := json.Marshal(map[string]any{
		"texts": texts, "model": model, "kind": string(kind), "normalize": true,
	})
	if err != nil {
		return EmbedResult{}, err
	}
	var res EmbedResult
	if err := c.do(ctx, http.MethodPost, "/embed", bytes.NewReader(payload), "application/json", &res); err != nil {
		return EmbedResult{}, err
	}
	if len(res.Vectors) != len(texts) {
		return EmbedResult{}, fmt.Errorf("inference: got %d vectors for %d texts", len(res.Vectors), len(texts))
	}
	return res, nil
}

// Embedder adapts the client to embed.Embedder, batching by 128.
type Embedder struct {
	Client    *Client
	ModelName string
}

// Model returns the embedding model id.
func (e Embedder) Model() string { return e.ModelName }

// Embed embeds texts in batches.
func (e Embedder) Embed(ctx context.Context, texts []string, kind embed.Kind) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += MaxEmbedBatch {
		end := min(start+MaxEmbedBatch, len(texts))
		res, err := e.Client.EmbedBatch(ctx, e.ModelName, texts[start:end], kind)
		if err != nil {
			return nil, err
		}
		out = append(out, res.Vectors...)
	}
	return out, nil
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, contentType string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("inference %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return fmt.Errorf("inference %s: read body: %w", path, err)
	}
	if resp.StatusCode == http.StatusNotImplemented {
		return ErrNotImplemented
	}
	if resp.StatusCode >= 300 {
		perr := &Error{Status: resp.StatusCode}
		if json.Unmarshal(raw, perr) != nil || perr.Title == "" {
			perr.Title = http.StatusText(resp.StatusCode)
			perr.Detail = truncate(string(raw), 300)
		}
		perr.Status = resp.StatusCode
		return perr
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("inference %s: decode: %w", path, err)
	}
	return nil
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
