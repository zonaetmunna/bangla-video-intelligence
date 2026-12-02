package pipeline

import (
	"errors"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
)

// ErrStop tells the queue not to retry: the job has already been marked failed.
var ErrStop = errors.New("pipeline: job failed, do not retry")

type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent marks an error that retrying cannot fix (bad input, over limits).
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

// IsPermanent reports whether retrying is pointless. A bad LLM answer is not permanent:
// the model may answer better next time.
func IsPermanent(err error) bool {
	var p permanentError
	if errors.As(err, &p) {
		return true
	}
	var ie *inference.Error
	if errors.As(err, &ie) {
		return !ie.Retryable()
	}
	var he *llm.HTTPError
	if errors.As(err, &he) {
		return !he.Retryable()
	}
	return errors.Is(err, llm.ErrReplayMiss)
}
