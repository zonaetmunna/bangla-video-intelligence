package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/media"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// Enqueuer schedules the next step of a job.
type Enqueuer interface {
	Enqueue(ctx context.Context, jobID uuid.UUID, step string) error
}

// Inference is the part of the inference client the pipeline uses.
type Inference interface {
	Transcribe(ctx context.Context, audio io.Reader, filename string, opt inference.ASROptions) (inference.ASRResult, error)
	VAD(ctx context.Context, audioURL string) ([]artifact.TimeSpan, error)
}

// Deps are the runner's collaborators. FFmpeg is nil when ffmpeg is not installed.
type Deps struct {
	Repo      store.Repo
	Store     storage.Store
	Inference Inference
	Embedder  embed.Embedder
	LLM       llm.Provider
	FFmpeg    *media.FFmpeg
	Queue     Enqueuer
	Logger    *slog.Logger
	// WorkDir holds temporary files (default os.TempDir()).
	WorkDir string
	// AllowedHosts for source_url imports (DESIGN.md: archive.org and the own bucket).
	AllowedHosts []string
	HTTP         *http.Client
	// MaxSourceBytes (default 2 GB) and MaxDurationS (default 3 h) limit uploads.
	MaxSourceBytes int64
	MaxDurationS   float64
	Renditions     []media.Rendition
	QuizPerChapter int
	Now            func() time.Time
}

// Runner runs pipeline steps.
type Runner struct {
	Deps
	impls map[string]stepImpl
}

// stepImpl is one step. key returns "" when the step is not cached.
// run must store the artifact when key != "". restore re-applies a cached artifact.
type stepImpl struct {
	key     func(ctx context.Context, sc *stepCtx) (string, error)
	run     func(ctx context.Context, sc *stepCtx, key string) error
	restore func(ctx context.Context, sc *stepCtx, a store.Artifact) error
}

// stepCtx carries the state of one step run.
type stepCtx struct {
	job   store.Job
	video store.Video
	dir   string
}

// tempDir returns a work folder for this step (created on first use).
func (r *Runner) tempDir(sc *stepCtx) (string, error) {
	if sc.dir != "" {
		return sc.dir, nil
	}
	d, err := os.MkdirTemp(r.WorkDir, "bvi-step-*")
	if err != nil {
		return "", err
	}
	sc.dir = d
	return d, nil
}

// New returns a runner with defaults filled in.
func New(d Deps) *Runner {
	if d.Logger == nil {
		d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 30 * time.Minute}
	}
	if d.MaxSourceBytes == 0 {
		d.MaxSourceBytes = 2 << 30
	}
	if d.MaxDurationS == 0 {
		d.MaxDurationS = 3 * 3600
	}
	if d.Embedder == nil {
		d.Embedder = embed.Fake{}
	}
	if d.LLM == nil {
		d.LLM = llm.Fake{}
	}
	if d.QuizPerChapter == 0 {
		d.QuizPerChapter = 3
	}
	r := &Runner{Deps: d}
	r.impls = r.registry()
	return r
}

// Attempt describes one delivery of a step task.
type Attempt struct {
	N     int  // 1-based attempt number
	Final bool // no retries left after this one
}

// Run runs one step of a job and schedules the next one. It returns:
//   - nil when the step is done (or nothing is left to do, for example the job was cancelled);
//   - ErrStop when the job failed for good (the queue must not retry);
//   - any other error when the step should be retried later.
func (r *Runner) Run(ctx context.Context, jobID uuid.UUID, step string, att Attempt) error {
	job, err := r.Repo.GetJob(ctx, jobID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: job %s not found", ErrStop, jobID)
	}
	if err != nil {
		return err
	}
	if job.State.IsFinal() {
		r.Logger.Info("job already final, dropping step", "job", jobID, "step", step, "state", job.State)
		return nil
	}
	s := job.Step(step)
	if s == nil {
		return fmt.Errorf("%w: job %s has no step %q", ErrStop, jobID, step)
	}
	impl, ok := r.impls[step]
	if !ok {
		return fmt.Errorf("%w: no handler for step %q", ErrStop, step)
	}
	if s.State == jobstate.StepSucceeded || s.State == jobstate.StepSkipped {
		return r.advance(ctx, jobID, step) // a duplicate delivery
	}
	if s.State == jobstate.StepRunning {
		// The worker stopped during this step (crash or timeout). Record it, then run again.
		msg := "worker stopped during the step"
		now := r.Now()
		if err := r.Repo.SetStep(ctx, jobID, step, store.StepUpdate{From: jobstate.StepRunning, To: jobstate.StepFailed,
			Key: s.Key, Attempts: s.Attempts, StartedAt: s.StartedAt, FinishedAt: &now, Error: &msg}); err != nil {
			return conflictOK(err)
		}
		s.State = jobstate.StepFailed
	}
	if err := r.markJobRunning(ctx, &job); err != nil {
		if errors.Is(err, errJobGone) {
			return nil
		}
		return err
	}
	video, err := r.Repo.GetVideo(ctx, job.VideoID)
	if err != nil {
		return err
	}
	sc := &stepCtx{job: job, video: video}
	defer func() {
		if sc.dir != "" {
			_ = os.RemoveAll(sc.dir)
		}
	}()

	key := ""
	if impl.key != nil {
		if key, err = impl.key(ctx, sc); err != nil {
			return r.fail(ctx, &job, s, key, err, att)
		}
	}
	// Cache hit on a pending step: re-apply and mark skipped (pending -> skipped).
	if key != "" && s.State == jobstate.StepPending {
		if a, err := r.Repo.GetArtifact(ctx, key); err == nil {
			if err := r.restore(ctx, impl, sc, a); err == nil {
				now := r.Now()
				if err := r.Repo.SetStep(ctx, jobID, step, store.StepUpdate{From: s.State, To: jobstate.StepSkipped,
					Key: key, Attempts: s.Attempts, StartedAt: &now, FinishedAt: &now}); err != nil {
					return conflictOK(err)
				}
				r.Logger.Info("step skipped (cache hit)", "job", jobID, "step", step, "key", key)
				return r.advance(ctx, jobID, step)
			}
		}
	}

	started := r.Now()
	attempts := s.Attempts + 1
	if err := r.Repo.SetStep(ctx, jobID, step, store.StepUpdate{From: s.State, To: jobstate.StepRunning,
		Key: key, Attempts: attempts, StartedAt: &started}); err != nil {
		return conflictOK(err)
	}
	running := *s
	running.State, running.Attempts, running.StartedAt = jobstate.StepRunning, attempts, &started

	err = r.execute(ctx, impl, sc, key)
	if err != nil {
		return r.fail(ctx, &job, &running, key, err, att)
	}
	fin := r.Now()
	if err := r.Repo.SetStep(ctx, jobID, step, store.StepUpdate{From: jobstate.StepRunning, To: jobstate.StepSucceeded,
		Key: key, Attempts: attempts, StartedAt: &started, FinishedAt: &fin}); err != nil {
		return conflictOK(err)
	}
	r.Logger.Info("step succeeded", "job", jobID, "step", step, "attempt", attempts, "took", fin.Sub(started).String())
	return r.advance(ctx, jobID, step)
}

// execute runs the step; on a cache hit after a failure it restores instead of recomputing.
func (r *Runner) execute(ctx context.Context, impl stepImpl, sc *stepCtx, key string) error {
	if key != "" {
		if a, err := r.Repo.GetArtifact(ctx, key); err == nil {
			if err := r.restore(ctx, impl, sc, a); err == nil {
				return nil
			}
		}
	}
	return impl.run(ctx, sc, key)
}

func (r *Runner) restore(ctx context.Context, impl stepImpl, sc *stepCtx, a store.Artifact) error {
	if impl.restore == nil {
		return nil
	}
	return impl.restore(ctx, sc, a)
}

var errJobGone = errors.New("job cancelled or final")

func (r *Runner) markJobRunning(ctx context.Context, job *store.Job) error {
	if job.State == jobstate.JobRunning {
		return nil
	}
	if err := jobstate.CheckJob(job.State, jobstate.JobRunning); err != nil {
		return fmt.Errorf("%w: %v", ErrStop, err)
	}
	if err := r.Repo.SetJobState(ctx, job.ID, job.State, jobstate.JobRunning, nil, nil); err != nil {
		if errors.Is(err, store.ErrConflict) {
			fresh, gerr := r.Repo.GetJob(ctx, job.ID)
			if gerr == nil && fresh.State.IsFinal() {
				return errJobGone
			}
		}
		return err
	}
	if job.State == jobstate.JobQueued {
		_ = r.Repo.SetVideoStatus(ctx, job.VideoID, store.VideoProcessing)
	}
	job.State = jobstate.JobRunning
	return nil
}

// fail records a failed attempt and decides: retry, continue (AI step), or fail the job.
func (r *Runner) fail(ctx context.Context, job *store.Job, s *store.Step, key string, cause error, att Attempt) error {
	msg := truncate(cause.Error(), 1000)
	now := r.Now()
	if s.State == jobstate.StepPending || s.State == jobstate.StepFailed {
		// The step failed before it started (for example a missing input). Record an attempt:
		// pending/failed -> running -> failed, as the state machine allows.
		attempts := s.Attempts + 1
		if err := r.Repo.SetStep(ctx, job.ID, s.Name, store.StepUpdate{From: s.State, To: jobstate.StepRunning,
			Key: key, Attempts: attempts, StartedAt: &now}); err != nil {
			return conflictOK(err)
		}
		s.State, s.Attempts, s.StartedAt = jobstate.StepRunning, attempts, &now
	}
	if s.State == jobstate.StepRunning {
		if err := r.Repo.SetStep(ctx, job.ID, s.Name, store.StepUpdate{From: jobstate.StepRunning, To: jobstate.StepFailed,
			Key: key, Attempts: s.Attempts, StartedAt: s.StartedAt, FinishedAt: &now, Error: &msg}); err != nil {
			return conflictOK(err)
		}
	}
	permanent := IsPermanent(cause)
	r.Logger.Warn("step failed", "job", job.ID, "step", s.Name, "attempt", att.N, "final", att.Final, "permanent", permanent, "err", cause)
	if !att.Final && !permanent {
		if err := r.Repo.SetJobState(ctx, job.ID, jobstate.JobRunning, jobstate.JobRetryScheduled, &msg, nil); err != nil {
			return conflictOK(err)
		}
		return cause
	}
	if IsAIStep(s.Name) {
		// The job still finishes, as ready_partial.
		return r.advance(ctx, job.ID, s.Name)
	}
	full := fmt.Sprintf("%s: %s", s.Name, msg)
	if err := r.Repo.SetJobState(ctx, job.ID, jobstate.JobRunning, jobstate.JobFailed, &full, &now); err != nil {
		return conflictOK(err)
	}
	_ = r.Repo.SetVideoStatus(ctx, job.VideoID, store.VideoFailed)
	return fmt.Errorf("%w: %s", ErrStop, full)
}

// advance enqueues the step after `step`, or finishes the job.
func (r *Runner) advance(ctx context.Context, jobID uuid.UUID, step string) error {
	job, err := r.Repo.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	if job.State.IsFinal() {
		return nil // cancelled while the step ran
	}
	for i, s := range job.Steps {
		if s.Name == step && i+1 < len(job.Steps) {
			return r.Queue.Enqueue(ctx, jobID, job.Steps[i+1].Name)
		}
	}
	return r.finish(ctx, job)
}

func (r *Runner) finish(ctx context.Context, job store.Job) error {
	final, status := jobstate.JobReady, store.VideoReady
	var failed []string
	for _, s := range job.Steps {
		if s.State == jobstate.StepFailed {
			failed = append(failed, s.Name)
		}
	}
	var msg *string
	if len(failed) > 0 {
		final, status = jobstate.JobReadyPartial, store.VideoReadyPartial
		m := "AI steps failed: " + strings.Join(failed, ", ")
		msg = &m
	}
	from := job.State
	if from != jobstate.JobRunning {
		if err := r.markJobRunning(ctx, &job); err != nil {
			return conflictOK(err)
		}
	}
	now := r.Now()
	if err := r.Repo.SetJobState(ctx, job.ID, jobstate.JobRunning, final, msg, &now); err != nil {
		return conflictOK(err)
	}
	r.Logger.Info("job finished", "job", job.ID, "state", final)
	return r.Repo.SetVideoStatus(ctx, job.VideoID, status)
}

// conflictOK turns a lost compare-and-set into "nothing to do": someone else (a cancel or a
// duplicate delivery) changed the state first.
func conflictOK(err error) error {
	if errors.Is(err, store.ErrConflict) {
		return nil
	}
	return err
}

// hashKey builds a step key: sha256 over the parts joined with a separator.
func hashKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	h.Write([]byte(CodeVersion))
	return hex.EncodeToString(h.Sum(nil))
}

// putJSON stores v as a step artifact and records the key.
func (r *Runner) putJSON(ctx context.Context, objectKey, stepKey string, v any, meta any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := storage.PutBytes(ctx, r.Store, objectKey, data, "application/json"); err != nil {
		return fmt.Errorf("store %s: %w", objectKey, err)
	}
	return r.putArtifact(ctx, stepKey, objectKey, int64(len(data)), meta)
}

func (r *Runner) putArtifact(ctx context.Context, stepKey, objectKey string, size int64, meta any) error {
	if stepKey == "" {
		return nil
	}
	var raw json.RawMessage
	if meta != nil {
		b, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		raw = b
	}
	return r.Repo.PutArtifact(ctx, store.Artifact{StepKey: stepKey, ObjectKey: objectKey, Bytes: size, Meta: raw})
}

func (r *Runner) readJSON(ctx context.Context, objectKey string, v any) error {
	data, err := storage.GetBytes(ctx, r.Store, objectKey)
	if err != nil {
		return fmt.Errorf("read %s: %w", objectKey, err)
	}
	return json.Unmarshal(data, v)
}

// input returns the artifact of an earlier step of this job.
func (r *Runner) input(ctx context.Context, sc *stepCtx, step string) (store.Artifact, error) {
	s := sc.job.Step(step)
	if s == nil || s.Key == "" {
		return store.Artifact{}, Permanent(fmt.Errorf("this job has no output of step %s", step))
	}
	a, err := r.Repo.GetArtifact(ctx, s.Key)
	if err != nil {
		return store.Artifact{}, fmt.Errorf("output of %s: %w", step, err)
	}
	return a, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
