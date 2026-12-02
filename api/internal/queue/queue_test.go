package queue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
)

type fakeRunner struct {
	got pipeline.Attempt
	err error
}

func (f *fakeRunner) Run(_ context.Context, _ uuid.UUID, _ string, a pipeline.Attempt) error {
	f.got = a
	return f.err
}

func TestNewTask(t *testing.T) {
	id := uuid.New()
	task, err := NewTask(id, pipeline.ASR)
	require.NoError(t, err)
	assert.Equal(t, TypeStep, task.Type())
	var p Payload
	require.NoError(t, json.Unmarshal(task.Payload(), &p))
	assert.Equal(t, Payload{JobID: id, Step: pipeline.ASR}, p)
}

func TestHandler(t *testing.T) {
	task, _ := NewTask(uuid.New(), pipeline.Chapters)
	r := &fakeRunner{}
	require.NoError(t, Handler(r)(context.Background(), task))
	assert.Equal(t, 1, r.got.N)
	assert.False(t, r.got.Final)

	r.err = pipeline.ErrStop
	err := Handler(r)(context.Background(), task)
	assert.ErrorIs(t, err, asynq.SkipRetry)

	r.err = errors.New("try again")
	err = Handler(r)(context.Background(), task)
	assert.NotErrorIs(t, err, asynq.SkipRetry)

	err = Handler(r)(context.Background(), asynq.NewTask(TypeStep, []byte("{bad")))
	assert.ErrorIs(t, err, asynq.SkipRetry)
}

func TestRetryDelay(t *testing.T) {
	task, _ := NewTask(uuid.New(), pipeline.Ingest)
	assert.Equal(t, 30*time.Second, RetryDelay(0, nil, task))
	assert.Equal(t, 2*time.Minute, RetryDelay(1, nil, task))
	assert.Equal(t, time.Minute, RetryDelay(0, nil, asynq.NewTask(TypeStep, []byte("x"))))
}
