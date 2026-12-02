package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/rag"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/search"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

const admin = "test-admin-token"

// fakeASR is the contract fake model: 5 s segments "নমুনা বাক্য {n}". Media is "FAKEMEDIA:<s>".
type fakeASR struct{}

func (fakeASR) Transcribe(_ context.Context, audio io.Reader, _ string, opt inference.ASROptions) (inference.ASRResult, error) {
	data, _ := io.ReadAll(audio)
	d, _ := strconv.ParseFloat(strings.TrimPrefix(string(data), "FAKEMEDIA:"), 64)
	res := inference.ASRResult{Model: opt.Model, Language: "bn", DurationS: d}
	words := []string{"loop", "array", "function", "variable"}
	for n := 0; float64(5*n) < d; n++ {
		res.Segments = append(res.Segments, artifact.Segment{Idx: n, StartS: float64(5 * n), EndS: math.Min(float64(5*n+5), d),
			Text: fmt.Sprintf("নমুনা বাক্য %d %s", n+1, words[n%len(words)]), Lang: "mixed"})
	}
	return res, nil
}

func (fakeASR) VAD(context.Context, string) ([]artifact.TimeSpan, error) {
	return nil, inference.ErrNotImplemented
}

// syncQueue runs each step right away, like a worker with no delay.
type syncQueue struct {
	runner *pipeline.Runner
	tasks  []func()
}

func (q *syncQueue) Enqueue(_ context.Context, job uuid.UUID, step string) error {
	q.tasks = append(q.tasks, func() {
		_ = q.runner.Run(context.Background(), job, step, pipeline.Attempt{N: 1, Final: true})
	})
	return nil
}

func (q *syncQueue) drain() {
	for len(q.tasks) > 0 {
		t := q.tasks[0]
		q.tasks = q.tasks[1:]
		t()
	}
}

type env struct {
	t     *testing.T
	repo  *store.Memory
	store *storage.FS
	queue *syncQueue
	h     http.Handler
	deps  Deps
}

func newEnv(t *testing.T) *env {
	repo := store.NewMemory()
	fs := &storage.FS{Root: t.TempDir(), BaseURL: "http://cdn.local/bvi"}
	q := &syncQueue{}
	q.runner = pipeline.New(pipeline.Deps{Repo: repo, Store: fs, Inference: fakeASR{}, Embedder: embed.Fake{},
		LLM: llm.Fake{}, Queue: q, WorkDir: t.TempDir(), QuizPerChapter: 1})
	d := Deps{Repo: repo, Store: fs, Queue: q, AdminToken: admin, AllowedHosts: []string{"archive.org"},
		Search:   &search.Service{Repo: repo, Embedder: embed.Fake{}},
		Asker:    &rag.Asker{Repo: repo, Embedder: embed.Fake{}, LLM: llm.Fake{}},
		AskLimit: NewRateLimiter(3, time.Hour), EventsPoll: 5 * time.Millisecond, EmbedModel: embed.FakeModel}
	return &env{t: t, repo: repo, store: fs, queue: q, h: NewRouter(d), deps: d}
}

func (e *env) do(method, path string, body any, headers ...string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func auth() []string { return []string{"Authorization", "Bearer " + admin} }

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v), rec.Body.String())
	return v
}

// processed creates, uploads and processes one public video and returns its id.
func (e *env) processed(seconds int) string {
	t := e.t
	rec := e.do(http.MethodPost, "/api/v1/videos", map[string]any{"title": "Loop", "licence": "CC-BY-4.0",
		"visibility": "public", "attribution": "Teacher"}, append(auth(), "Idempotency-Key", uuid.NewString())...)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[videoCreated](t, rec)
	require.NotNil(t, created.UploadURL)
	id := created.Video.ID
	require.NoError(t, storage.PutBytes(context.Background(), e.store, storage.UploadKey(id),
		[]byte(fmt.Sprintf("FAKEMEDIA:%d", seconds)), "video/mp4"))
	rec = e.do(http.MethodPost, "/api/v1/videos/"+id+"/process", nil, auth()...)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	e.queue.drain()
	return id
}

func TestCreateVideoValidationAndIdempotency(t *testing.T) {
	e := newEnv(t)
	body := map[string]any{"title": "T", "licence": "CC-BY-4.0"}
	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodPost, "/api/v1/videos", body, "Idempotency-Key", "12345678").Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, "/api/v1/videos", body, auth()...).Code)

	bad := map[string]any{"title": "T", "licence": "CC-BY-NC-4.0"}
	rec := e.do(http.MethodPost, "/api/v1/videos", bad, append(auth(), "Idempotency-Key", "key-00001")...)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
	p := decodeBody[Problem](t, rec)
	assert.Equal(t, "invalid_input", p.Code)

	url := map[string]any{"title": "T", "licence": "own", "source_url": "https://evil.com/a.mp4"}
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, "/api/v1/videos", url, append(auth(), "Idempotency-Key", "key-00002")...).Code)

	first := e.do(http.MethodPost, "/api/v1/videos", body, append(auth(), "Idempotency-Key", "key-00003")...)
	require.Equal(t, http.StatusCreated, first.Code)
	again := e.do(http.MethodPost, "/api/v1/videos", body, append(auth(), "Idempotency-Key", "key-00003")...)
	require.Equal(t, http.StatusOK, again.Code)
	assert.Equal(t, decodeBody[videoCreated](t, first).Video.ID, decodeBody[videoCreated](t, again).Video.ID)

	// Private by default: hidden without the admin token.
	id := decodeBody[videoCreated](t, first).Video.ID
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/videos/"+id, nil).Code)
	assert.Equal(t, http.StatusOK, e.do(http.MethodGet, "/api/v1/videos/"+id, nil, auth()...).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/videos/not-a-uuid", nil).Code)
}

func TestEndToEndArtifacts(t *testing.T) {
	e := newEnv(t)
	id := e.processed(64)

	v := decodeBody[videoJSON](t, e.do(http.MethodGet, "/api/v1/videos/"+id, nil))
	assert.Equal(t, "ready", v.Status)
	assert.Equal(t, []string{"bn", "en"}, v.SubtitleLangs)
	require.NotNil(t, v.LatestJobID)

	job := decodeBody[jobJSON](t, e.do(http.MethodGet, "/api/v1/jobs/"+*v.LatestJobID, nil, auth()...))
	assert.Equal(t, "ready", job.State)
	assert.Equal(t, "ingest", job.Steps[0].Step)
	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodGet, "/api/v1/jobs/"+*v.LatestJobID, nil).Code)

	tr := decodeBody[artifact.Transcript](t, e.do(http.MethodGet, "/api/v1/videos/"+id+"/transcript", nil))
	assert.Equal(t, artifact.SchemaVersion, tr.SchemaVersion)
	assert.Equal(t, "bn", tr.Language)
	require.NoError(t, artifact.ValidateSegments(tr.Segments))
	en := decodeBody[artifact.Transcript](t, e.do(http.MethodGet, "/api/v1/videos/"+id+"/transcript?lang=en", nil))
	assert.Equal(t, "translation", en.Source)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodGet, "/api/v1/videos/"+id+"/transcript?lang=fr", nil).Code)

	rec := e.do(http.MethodGet, "/api/v1/videos/"+id+"/subtitles.vtt", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "text/vtt; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.NoError(t, vtt.Validate(rec.Body.String()))

	chs := decodeBody[artifact.Chapters](t, e.do(http.MethodGet, "/api/v1/videos/"+id+"/chapters", nil))
	assert.NoError(t, artifact.ValidateChapters(chs.Chapters))
	quiz := decodeBody[artifact.Quiz](t, e.do(http.MethodGet, "/api/v1/videos/"+id+"/quiz", nil))
	assert.NotEmpty(t, quiz.Questions)

	list := decodeBody[struct {
		Items []videoJSON `json:"items"`
	}](t, e.do(http.MethodGet, "/api/v1/videos", nil))
	assert.Len(t, list.Items, 1)
}

func TestSearchAndAsk(t *testing.T) {
	e := newEnv(t)
	id := e.processed(64)

	res := decodeBody[struct {
		Query string      `json:"query"`
		Hits  []searchHit `json:"hits"`
	}](t, e.do(http.MethodGet, "/api/v1/search?q=ARRAY&limit=5", nil))
	require.NotEmpty(t, res.Hits)
	assert.Equal(t, id, res.Hits[0].VideoID)
	assert.Contains(t, res.Hits[0].Snippet, "array")
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodGet, "/api/v1/search?q=", nil).Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodGet, "/api/v1/search?q=x&limit=99", nil).Code)

	rec := e.do(http.MethodPost, "/api/v1/videos/"+id+"/ask", map[string]any{"question": "array কী?"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ans := decodeBody[rag.Answer](t, rec)
	assert.False(t, ans.NotFound)
	require.NotEmpty(t, ans.Citations)
	assert.Equal(t, "fake", ans.Model)

	// SSE: token events, then citations, then done.
	rec = e.do(http.MethodPost, "/api/v1/videos/"+id+"/ask", map[string]any{"question": "loop কী?"}, "Accept", "text/event-stream")
	require.Equal(t, http.StatusOK, rec.Code)
	events := parseSSE(t, rec.Body.String())
	require.GreaterOrEqual(t, len(events), 3)
	assert.Equal(t, "token", events[0][0])
	assert.Equal(t, "citations", events[len(events)-2][0])
	assert.Equal(t, "done", events[len(events)-1][0])

	// Limit is 3 per hour in this test; this is the 3rd, the 4th is refused.
	assert.Equal(t, http.StatusOK, e.do(http.MethodPost, "/api/v1/videos/"+id+"/ask", map[string]any{"question": "x"}).Code)
	rec = e.do(http.MethodPost, "/api/v1/videos/"+id+"/ask", map[string]any{"question": "x"})
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))
}

func TestJobEventsAndCancel(t *testing.T) {
	e := newEnv(t)
	id := e.processed(10)
	v := decodeBody[videoJSON](t, e.do(http.MethodGet, "/api/v1/videos/"+id, nil))

	srv := httptest.NewServer(e.h)
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/jobs/"+*v.LatestJobID+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	events := parseSSE(t, string(body))
	require.Len(t, events, 1, "a final job sends one event and the stream ends")
	assert.Equal(t, "job", events[0][0])

	// Cancel: a finished job is a conflict; a queued one is cancelled.
	assert.Equal(t, http.StatusConflict, e.do(http.MethodPost, "/api/v1/jobs/"+*v.LatestJobID+"/cancel", nil, auth()...).Code)
	vid, _ := uuid.Parse(id)
	j, err := e.repo.CreateJob(context.Background(), vid, "reembed", store.JobConfig{}, pipeline.Steps("reembed", store.JobConfig{}))
	require.NoError(t, err)
	assert.Equal(t, http.StatusConflict, e.do(http.MethodPost, "/api/v1/videos/"+id+"/process", nil, auth()...).Code,
		"a second job while one is active")
	assert.Equal(t, http.StatusAccepted, e.do(http.MethodPost, "/api/v1/jobs/"+j.ID.String()+"/cancel", nil, auth()...).Code)
	got, _ := e.repo.GetJob(context.Background(), j.ID)
	assert.Equal(t, jobstate.JobCancelled, got.State)
}

func TestProcessErrors(t *testing.T) {
	e := newEnv(t)
	rec := e.do(http.MethodPost, "/api/v1/videos", map[string]any{"title": "T", "licence": "own"},
		append(auth(), "Idempotency-Key", "key-12345")...)
	id := decodeBody[videoCreated](t, rec).Video.ID
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, "/api/v1/videos/"+id+"/process",
		map[string]any{"pipeline": "turbo"}, auth()...).Code)
	assert.Equal(t, http.StatusConflict, e.do(http.MethodPost, "/api/v1/videos/"+id+"/process",
		map[string]any{"pipeline": "reasr"}, auth()...).Code)

	e.deps.Queue = failingQueue{}
	h := NewRouter(e.deps)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/videos/"+id+"/process", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	assert.Equal(t, http.StatusServiceUnavailable, out.Code)
}

type failingQueue struct{}

func (failingQueue) Enqueue(context.Context, uuid.UUID, string) error {
	return errors.New("redis down")
}

func TestAdminDisabledWithoutToken(t *testing.T) {
	e := newEnv(t)
	e.deps.AdminToken = ""
	h := NewRouter(e.deps)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/videos", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestRateLimiterWindow(t *testing.T) {
	l := NewRateLimiter(2, time.Minute)
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	ok, _ := l.Allow("a")
	assert.True(t, ok)
	ok, _ = l.Allow("a")
	assert.True(t, ok)
	ok, wait := l.Allow("a")
	assert.False(t, ok)
	assert.Equal(t, time.Minute, wait)
	ok, _ = l.Allow("b")
	assert.True(t, ok)
	now = now.Add(time.Minute)
	ok, _ = l.Allow("a")
	assert.True(t, ok)
	assert.True(t, licenceAllowed("CC-BY-SA-4.0"))
	assert.False(t, licenceAllowed("cc by nd"))
}

// parseSSE returns [event, data] pairs.
func parseSSE(t *testing.T, body string) [][2]string {
	t.Helper()
	var out [][2]string
	var ev string
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			ev = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			out = append(out, [2]string{ev, strings.TrimPrefix(line, "data: ")})
		}
	}
	return out
}
