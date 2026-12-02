// Package queue connects the pipeline to Asynq (Redis). One task = one pipeline step.
// Postgres stays the source of truth; Redis only holds the queue.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
)

// TypeStep is the Asynq task type for a pipeline step.
const TypeStep = "pipeline:step"

// Queues and their weights. Laptop friendly: media and ASR are heavy.
var Queues = map[string]int{"media": 3, "asr": 2, "ai": 1}

// Payload is the task body.
type Payload struct {
	JobID uuid.UUID `json:"job_id"`
	Step  string    `json:"step"`
}

// NewTask builds the task with the step's queue, retries and timeout. The task id is
// "{job}:{step}", so the same step of the same job cannot be queued twice at once.
func NewTask(jobID uuid.UUID, step string) (*asynq.Task, error) {
	body, err := json.Marshal(Payload{JobID: jobID, Step: step})
	if err != nil {
		return nil, err
	}
	pol := pipeline.PolicyFor(step)
	return asynq.NewTask(TypeStep, body,
		asynq.Queue(pol.Queue),
		asynq.MaxRetry(max(pol.MaxAttempts-1, 0)),
		asynq.Timeout(pol.Timeout),
		asynq.TaskID(jobID.String()+":"+step),
	), nil
}

// Enqueuer adds step tasks to Asynq.
type Enqueuer struct {
	Client *asynq.Client
}

// Enqueue queues one step. A task that is already queued counts as success.
func (e Enqueuer) Enqueue(ctx context.Context, jobID uuid.UUID, step string) error {
	t, err := NewTask(jobID, step)
	if err != nil {
		return err
	}
	_, err = e.Client.EnqueueContext(ctx, t)
	if errors.Is(err, asynq.ErrTaskIDConflict) || errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
}

// StepRunner is what the handler calls (pipeline.Runner in production).
type StepRunner interface {
	Run(ctx context.Context, jobID uuid.UUID, step string, att pipeline.Attempt) error
}

// Handler returns the Asynq handler for TypeStep.
func Handler(r StepRunner) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p Payload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("bad payload: %v: %w", err, asynq.SkipRetry)
		}
		retried, _ := asynq.GetRetryCount(ctx)
		maxRetry, ok := asynq.GetMaxRetry(ctx)
		if !ok {
			maxRetry = pipeline.PolicyFor(p.Step).MaxAttempts - 1
		}
		err := r.Run(ctx, p.JobID, p.Step, pipeline.Attempt{N: retried + 1, Final: retried >= maxRetry})
		if errors.Is(err, pipeline.ErrStop) {
			return fmt.Errorf("%v: %w", err, asynq.SkipRetry)
		}
		return err
	}
}

// RetryDelay uses each step's backoff table (DESIGN.md section 3.4).
// Asynq passes n = retries done so far (0 before the first retry).
func RetryDelay(n int, _ error, t *asynq.Task) time.Duration {
	var p Payload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return time.Minute
	}
	return pipeline.PolicyFor(p.Step).Delay(n + 1)
}
