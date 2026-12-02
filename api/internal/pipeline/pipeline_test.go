package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/media"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

// fakeInference follows the contract's fake ASR model: for audio of d seconds, segment n covers
// [5n, min(5n+5, d)) with text "নমুনা বাক্য {n+1}". The test "media" is a text file
// "FAKEMEDIA:<seconds>"; real audio (ffmpeg tests) uses DefaultDuration.
type fakeInference struct {
	mu              sync.Mutex
	DefaultDuration float64
	Fail            func(call int) error
	calls           int
}

func (f *fakeInference) Transcribe(_ context.Context, audio io.Reader, _ string, opt inference.ASROptions) (inference.ASRResult, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.mu.Unlock()
	if f.Fail != nil {
		if err := f.Fail(call); err != nil {
			return inference.ASRResult{}, err
		}
	}
	data, _ := io.ReadAll(audio)
	d := f.DefaultDuration
	if s, ok := strings.CutPrefix(string(data), "FAKEMEDIA:"); ok {
		d, _ = strconv.ParseFloat(strings.TrimSpace(s), 64)
	}
	res := inference.ASRResult{Model: opt.Model, Language: "bn", DurationS: d + opt.OffsetS}
	conf := 1.0
	for n := 0; float64(5*n) < d; n++ {
		res.Segments = append(res.Segments, artifact.Segment{Idx: n, StartS: opt.OffsetS + float64(5*n),
			EndS: opt.OffsetS + math.Min(float64(5*n+5), d), Text: fmt.Sprintf("নমুনা বাক্য %d", n+1), Lang: "bn", Confidence: &conf})
	}
	return res, nil
}

func (f *fakeInference) VAD(context.Context, string) ([]artifact.TimeSpan, error) {
	return nil, inference.ErrNotImplemented
}

func (f *fakeInference) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type task struct {
	job     uuid.UUID
	step    string
	attempt int
}

// queue emulates Asynq: tasks run in order; failures are retried up to the step's MaxAttempts.
type queue struct{ tasks []task }

func (q *queue) Enqueue(_ context.Context, job uuid.UUID, step string) error {
	q.tasks = append(q.tasks, task{job: job, step: step, attempt: 1})
	return nil
}

type countingLLM struct {
	llm.Provider
	mu    sync.Mutex
	calls int
}

func (c *countingLLM) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return c.Provider.Complete(ctx, r)
}

type harness struct {
	t      *testing.T
	repo   *store.Memory
	store  *storage.FS
	inf    *fakeInference
	llm    *countingLLM
	q      *queue
	runner *Runner
	errors []error
}

func newHarness(t *testing.T, ff *media.FFmpeg, provider llm.Provider) *harness {
	t.Helper()
	if provider == nil {
		provider = llm.Fake{}
	}
	h := &harness{t: t, repo: store.NewMemory(), store: &storage.FS{Root: t.TempDir()},
		inf: &fakeInference{DefaultDuration: 3}, llm: &countingLLM{Provider: provider}, q: &queue{}}
	h.runner = New(Deps{Repo: h.repo, Store: h.store, Inference: h.inf, Embedder: embed.Fake{}, LLM: h.llm,
		FFmpeg: ff, Queue: h.q, WorkDir: t.TempDir(), QuizPerChapter: 1, AllowedHosts: []string{"archive.org"},
		Renditions: []media.Rendition{{Name: "240p", Height: 240, VideoBitrate: 300, AudioBitrate: 64}}})
	return h
}

// upload creates a video and puts the source file at its upload key.
func (h *harness) upload(content []byte) store.Video {
	ctx := context.Background()
	v, err := h.repo.CreateVideo(ctx, store.NewVideo{Title: "Loop lecture", Licence: "CC-BY-4.0", Visibility: "public"})
	require.NoError(h.t, err)
	v.SourceKey = storage.UploadKey(v.ID.String())
	if content != nil {
		require.NoError(h.t, storage.PutBytes(ctx, h.store, v.SourceKey, content, "video/mp4"))
	}
	return v
}

func (h *harness) start(v store.Video, pipeline string, cfg store.JobConfig) uuid.UUID {
	ctx := context.Background()
	j, err := h.repo.CreateJob(ctx, v.ID, pipeline, cfg, Steps(pipeline, cfg))
	require.NoError(h.t, err)
	require.NoError(h.t, h.q.Enqueue(ctx, j.ID, j.Steps[0].Name))
	return j.ID
}

// drain runs queued tasks like Asynq would (without waiting for backoff).
func (h *harness) drain() {
	for guard := 0; len(h.q.tasks) > 0 && guard < 500; guard++ {
		tk := h.q.tasks[0]
		h.q.tasks = h.q.tasks[1:]
		pol := PolicyFor(tk.step)
		err := h.runner.Run(context.Background(), tk.job, tk.step, Attempt{N: tk.attempt, Final: tk.attempt >= pol.MaxAttempts})
		if err == nil {
			continue
		}
		h.errors = append(h.errors, err)
		if !errors.Is(err, ErrStop) && tk.attempt < pol.MaxAttempts {
			h.q.tasks = append(h.q.tasks, task{job: tk.job, step: tk.step, attempt: tk.attempt + 1})
		}
	}
}

func (h *harness) job(id uuid.UUID) store.Job {
	j, err := h.repo.GetJob(context.Background(), id)
	require.NoError(h.t, err)
	return j
}

var fullCfg = store.JobConfig{ASRModel: "fake", Chapters: true, Translate: true, Quiz: true}

func TestFullPipelineWithoutFFmpeg(t *testing.T) {
	h := newHarness(t, nil, nil)
	v := h.upload([]byte("FAKEMEDIA:62"))
	id := h.start(v, PipelineFull, fullCfg)
	h.drain()
	ctx := context.Background()

	j := h.job(id)
	require.Equal(t, jobstate.JobReady, j.State, "errors: %v", h.errors)
	for _, s := range j.Steps {
		assert.Equal(t, jobstate.StepSucceeded, s.State, s.Name)
		assert.Equal(t, 1, s.Attempts, s.Name)
	}
	vid, _ := h.repo.GetVideo(ctx, v.ID)
	assert.Equal(t, store.VideoReady, vid.Status)
	require.NotNil(t, vid.SourceSHA256)
	require.NotNil(t, vid.DurationS)
	assert.Equal(t, 62.0, *vid.DurationS) // from ASR, since there is no ffprobe
	assert.Nil(t, vid.ManifestKey)        // no ffmpeg, no HLS

	bn, err := h.repo.CurrentTranscript(ctx, v.ID, "bn")
	require.NoError(t, err)
	require.Len(t, bn.Segments, 13)
	assert.Equal(t, "নমুনা বাক্য 1", bn.Segments[0].Text)
	require.NoError(t, artifact.ValidateSegments(bn.Segments))
	require.NotNil(t, bn.VTTKey)
	text, err := storage.GetBytes(ctx, h.store, *bn.VTTKey)
	require.NoError(t, err)
	assert.NoError(t, vtt.Validate(string(text)))
	assert.Contains(t, string(text), "X-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:0")

	en, err := h.repo.CurrentTranscript(ctx, v.ID, "en")
	require.NoError(t, err)
	assert.Equal(t, len(bn.Segments), len(en.Segments))
	assert.Equal(t, bn.Segments[3].StartS, en.Segments[3].StartS)
	langs, _ := h.repo.SubtitleLangs(ctx, v.ID)
	assert.Equal(t, []string{"bn", "en"}, langs)

	chs, err := h.repo.GetChapters(ctx, v.ID)
	require.NoError(t, err)
	assert.NoError(t, artifact.ValidateChapters(chs.Chapters))
	quiz, err := h.repo.GetQuiz(ctx, v.ID)
	require.NoError(t, err)
	assert.Len(t, quiz.Questions, len(chs.Chapters))
	chunks, err := h.repo.ListChunks(ctx, bn.ID)
	require.NoError(t, err)
	require.NotEmpty(t, chunks)
	assert.Len(t, chunks[0].Embedding, embed.FakeDim)
}

func TestReRunUsesCache(t *testing.T) {
	h := newHarness(t, nil, nil)
	v := h.upload([]byte("FAKEMEDIA:30"))
	first := h.start(v, PipelineFull, fullCfg)
	h.drain()
	require.Equal(t, jobstate.JobReady, h.job(first).State)
	asrCalls, llmCalls := h.inf.Calls(), h.llm.calls
	ctx := context.Background()
	before, _ := h.repo.CurrentTranscript(ctx, v.ID, "bn")

	second := h.start(v, PipelineReASR, fullCfg)
	h.drain()
	j := h.job(second)
	require.Equal(t, jobstate.JobReady, j.State, "errors: %v", h.errors)
	assert.Equal(t, asrCalls, h.inf.Calls(), "ASR is not called again")
	assert.Equal(t, llmCalls, h.llm.calls, "the LLM is not called again")
	for _, name := range []string{ExtractAudio, ASR, Align, Embed, Chapters, Translate, Quiz} {
		assert.Equal(t, jobstate.StepSkipped, j.Step(name).State, name)
	}
	after, _ := h.repo.CurrentTranscript(ctx, v.ID, "bn")
	assert.Equal(t, before.Version, after.Version, "same output does not make a new transcript version")
}

func TestAIStepFailureGivesReadyPartial(t *testing.T) {
	broken := llm.Fake{Respond: func(llm.Request) (string, error) { return "", errors.New("free tier quota used up") }}
	h := newHarness(t, nil, broken)
	v := h.upload([]byte("FAKEMEDIA:20"))
	id := h.start(v, PipelineFull, fullCfg)
	h.drain()
	j := h.job(id)
	require.Equal(t, jobstate.JobReadyPartial, j.State)
	assert.Equal(t, jobstate.StepFailed, j.Step(Chapters).State)
	assert.Equal(t, 5, j.Step(Chapters).Attempts)
	assert.Equal(t, jobstate.StepFailed, j.Step(Quiz).State)
	assert.Equal(t, 1, j.Step(Quiz).Attempts, "no chapters is permanent: no retries")
	assert.Equal(t, jobstate.StepSucceeded, j.Step(WebVTT).State)
	assert.Equal(t, jobstate.StepSucceeded, j.Step(Index).State)
	require.NotNil(t, j.Error)
	assert.Contains(t, *j.Error, "chapters")
	vid, _ := h.repo.GetVideo(context.Background(), v.ID)
	assert.Equal(t, store.VideoReadyPartial, vid.Status)
}

func TestRetryThenSuccess(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.inf.Fail = func(call int) error {
		if call == 1 {
			return &inference.Error{Status: 503, Code: "model_unavailable"}
		}
		return nil
	}
	v := h.upload([]byte("FAKEMEDIA:12"))
	id := h.start(v, PipelineFull, store.JobConfig{})
	h.drain()
	j := h.job(id)
	require.Equal(t, jobstate.JobReady, j.State)
	assert.Equal(t, 2, j.Step(ASR).Attempts)
	assert.Nil(t, j.Step(ASR).Error, "a later success clears the error")
}

func TestPermanentFailureFailsJob(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.inf.Fail = func(int) error { return &inference.Error{Status: 415, Code: "unsupported_media"} }
	v := h.upload([]byte("FAKEMEDIA:12"))
	id := h.start(v, PipelineFull, fullCfg)
	h.drain()
	j := h.job(id)
	require.Equal(t, jobstate.JobFailed, j.State)
	assert.Equal(t, 1, j.Step(ASR).Attempts)
	assert.Equal(t, jobstate.StepPending, j.Step(Normalise).State)
	require.NotEmpty(t, h.errors)
	assert.ErrorIs(t, h.errors[len(h.errors)-1], ErrStop)
	vid, _ := h.repo.GetVideo(context.Background(), v.ID)
	assert.Equal(t, store.VideoFailed, vid.Status)
}

func TestMissingUploadAndBadSourceURL(t *testing.T) {
	h := newHarness(t, nil, nil)
	v := h.upload(nil)
	id := h.start(v, PipelineFull, fullCfg)
	h.drain()
	j := h.job(id)
	require.Equal(t, jobstate.JobFailed, j.State)
	assert.Contains(t, *j.Error, "upload not found")

	ctx := context.Background()
	bad := "https://evil.example.com/a.mp4"
	v2, err := h.repo.CreateVideo(ctx, store.NewVideo{Title: "x", Licence: "own", SourceURL: &bad})
	require.NoError(t, err)
	id2 := h.start(v2, PipelineFull, fullCfg)
	h.drain()
	assert.Contains(t, *h.job(id2).Error, "allow-list")
}

func TestCancelStopsThePipeline(t *testing.T) {
	h := newHarness(t, nil, nil)
	v := h.upload([]byte("FAKEMEDIA:12"))
	id := h.start(v, PipelineFull, fullCfg)
	// Run only the first task, then cancel.
	tk := h.q.tasks[0]
	h.q.tasks = nil
	require.NoError(t, h.runner.Run(context.Background(), tk.job, tk.step, Attempt{N: 1}))
	require.Len(t, h.q.tasks, 1)
	j := h.job(id)
	require.NoError(t, h.repo.SetJobState(context.Background(), id, j.State, jobstate.JobCancelled, nil, nil))
	h.drain()
	j = h.job(id)
	assert.Equal(t, jobstate.JobCancelled, j.State)
	assert.Equal(t, jobstate.StepPending, j.Step(ExtractAudio).State)
}

func TestDuplicateDeliveryIsHarmless(t *testing.T) {
	h := newHarness(t, nil, nil)
	v := h.upload([]byte("FAKEMEDIA:12"))
	id := h.start(v, PipelineFull, store.JobConfig{})
	h.drain()
	require.Equal(t, jobstate.JobReady, h.job(id).State)
	// A late duplicate of a finished step changes nothing.
	require.NoError(t, h.runner.Run(context.Background(), id, ASR, Attempt{N: 1}))
	assert.Equal(t, jobstate.JobReady, h.job(id).State)
}

func TestStepsAndPolicies(t *testing.T) {
	assert.Equal(t, []string{Embed, Index}, Steps(PipelineReEmbed, fullCfg))
	s := Steps(PipelineFull, store.JobConfig{Chapters: true})
	assert.Equal(t, Ingest, s[0])
	assert.Contains(t, s, Chapters)
	assert.NotContains(t, s, Translate)
	assert.NotContains(t, s, Quiz)
	assert.Equal(t, 5, PolicyFor(Chapters).MaxAttempts)
	assert.Equal(t, "asr", PolicyFor(ASR).Queue)
	p := PolicyFor(Ingest)
	assert.Equal(t, p.Backoff[2], p.Delay(9))
	assert.True(t, IsAIStep(Embed))
	assert.False(t, IsAIStep(WebVTT))
	assert.True(t, hostAllowed("ia800.us.archive.org", []string{"archive.org"}))
	assert.False(t, hostAllowed("archive.org.evil.com", []string{"archive.org"}))
	assert.Equal(t, "flac", detectExt([]byte("fLaC...."), ""))
	assert.Equal(t, "mkv", detectExt([]byte("xx"), "lecture.MKV"))
}

// TestFullPipelineWithFFmpeg runs the real media path: extract audio, cut windows, HLS, manifest.
func TestFullPipelineWithFFmpeg(t *testing.T) {
	ff, err := media.Find()
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	clip := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command(ff.FFmpeg, "-nostdin", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=duration=4:size=320x240:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest", clip)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot make a test clip: %v %s", err, out)
	}
	data, err := os.ReadFile(clip)
	require.NoError(t, err)

	h := newHarness(t, ff, nil)
	h.inf.DefaultDuration = 4
	v := h.upload(data)
	id := h.start(v, PipelineFull, fullCfg)
	h.drain()
	j := h.job(id)
	require.Equal(t, jobstate.JobReady, j.State, "errors: %v", h.errors)

	ctx := context.Background()
	vid, _ := h.repo.GetVideo(ctx, v.ID)
	require.NotNil(t, vid.DurationS)
	assert.InDelta(t, 4.0, *vid.DurationS, 0.3)
	assert.True(t, strings.HasPrefix(vid.SourceKey, "src/") && strings.HasSuffix(vid.SourceKey, ".mp4"))
	require.NotNil(t, vid.ManifestKey)
	master, err := storage.GetBytes(ctx, h.store, *vid.ManifestKey)
	require.NoError(t, err)
	assert.Contains(t, string(master), `LANGUAGE="bn"`)
	assert.Contains(t, string(master), `LANGUAGE="en"`)
	assert.Contains(t, string(master), "240p/index.m3u8")
	a, err := h.repo.GetArtifact(ctx, j.Step(ExtractAudio).Key)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(a.ObjectKey, "audio/"))
}
