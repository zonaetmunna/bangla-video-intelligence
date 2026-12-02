// Package llm is the one interface to every LLM provider (CONTRACTS.md section 10):
// fake (default, deterministic), ollama, gemini, github, groq and openai_compatible.
// Tests only use the fake provider or recorded answers (Replay); they never call a network LLM.
package llm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Roles.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Tasks. The fake provider uses the task to build a matching answer.
const (
	TaskChapters  = "chapters"
	TaskQuiz      = "quiz"
	TaskTranslate = "translate"
	TaskAsk       = "ask"
)

// Message is one chat message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request is one completion request.
type Request struct {
	Task          string
	PromptVersion string
	Messages      []Message
	JSON          bool // ask for a JSON object answer
	Temperature   float64
	MaxTokens     int
}

// Response is the full answer.
type Response struct {
	Text      string `json:"text"`
	Model     string `json:"model"`
	TokensIn  int    `json:"tokens_in"`
	TokensOut int    `json:"tokens_out"`
	Cached    bool   `json:"-"`
}

// Provider is an LLM backend.
type Provider interface {
	// ID is "provider/model", for example "ollama/qwen3:4b-instruct", or "fake".
	ID() string
	Complete(ctx context.Context, req Request) (Response, error)
	// Stream calls onToken for each piece of text, then returns the full answer.
	Stream(ctx context.Context, req Request, onToken func(string) error) (Response, error)
}

// ErrReplayMiss is returned in replay mode when no recording exists. It is never a network call.
var ErrReplayMiss = errors.New("llm: no recorded answer for this request (replay mode)")

// HTTPError is a failed provider call.
type HTTPError struct {
	Status     int
	Body       string
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("llm: HTTP %d: %s", e.Status, e.Body)
}

// Retryable reports whether the call may succeed later (rate limit or server error).
func (e *HTTPError) Retryable() bool { return e.Status == 429 || e.Status >= 500 }

// IsRetryable reports whether err is worth retrying.
func IsRetryable(err error) bool {
	var h *HTTPError
	if errors.As(err, &h) {
		return h.Retryable()
	}
	return !errors.Is(err, ErrReplayMiss) && !errors.Is(err, context.Canceled)
}

// streamByComplete gives Stream to providers that only complete in one go.
func streamByComplete(ctx context.Context, p Provider, req Request, onToken func(string) error) (Response, error) {
	res, err := p.Complete(ctx, req)
	if err != nil {
		return res, err
	}
	if onToken != nil {
		if err := onToken(res.Text); err != nil {
			return res, err
		}
	}
	return res, nil
}
