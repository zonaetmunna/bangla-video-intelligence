package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var noSleep = RetryPolicy{Attempts: 3, Base: time.Millisecond, Max: time.Millisecond,
	Sleep: func(context.Context, time.Duration) error { return nil }}

func userReq(task, content string) Request {
	return Request{Task: task, PromptVersion: task + "-v1", Messages: []Message{
		{Role: RoleSystem, Content: "rules"}, {Role: RoleUser, Content: content}}}
}

func TestFakeChaptersQuizTranslateAsk(t *testing.T) {
	ctx := context.Background()
	f := Fake{}

	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, fmt.Sprintf("[%d.000] বাক্য %d", i*5, i))
	}
	res, err := f.Complete(ctx, userReq(TaskChapters, strings.Join(lines, "\n")))
	require.NoError(t, err)
	var ch struct {
		Chapters []struct {
			StartS float64 `json:"start_s"`
		} `json:"chapters"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Text), &ch))
	assert.Len(t, ch.Chapters, 3)

	res, err = f.Complete(ctx, userReq(TaskQuiz, "### Chapter 0 [0.000-30.000]\nএকটি দুটি\n\n### Chapter 1 [30.000-60.000]\nতিন"))
	require.NoError(t, err)
	assert.Contains(t, res.Text, `"source_end_s":60`)

	res, err = f.Complete(ctx, userReq(TaskTranslate, `Translate: [{"idx":0,"text":"আমি"}]`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[{"idx":0,"text":"[en] আমি"}]}`, res.Text)

	var streamed strings.Builder
	res, err = f.Stream(ctx, userReq(TaskAsk, "[1] (0.000-50.000) লুপ মানে বারবার চলা"), func(s string) error {
		streamed.WriteString(s)
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, res.Text, streamed.String())
	assert.Contains(t, res.Text, "[1]")
}

func TestOpenAICompleteAndStream(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		assert.Equal(t, "Bearer k", r.Header.Get("Authorization"))
		var body oaRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		if calls == 1 { // first call is rate limited
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"হ্যালো \"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"[1]\"}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		assert.Equal(t, "json_object", body.ResponseFormat["type"])
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{}"}}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`))
	}))
	defer srv.Close()

	o := &OpenAI{Name: "ollama", BaseURL: srv.URL + "/v1", Model: "m", APIKey: "k", Retry: noSleep}
	req := userReq(TaskChapters, "x")
	req.JSON = true
	res, err := o.Complete(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, "{}", res.Text)
	assert.Equal(t, "ollama/m", res.Model)
	assert.Equal(t, 3, res.TokensIn)

	var tokens []string
	res, err = o.Stream(context.Background(), userReq(TaskAsk, "q"), func(s string) error {
		tokens = append(tokens, s)
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"হ্যালো ", "[1]"}, tokens)
	assert.Equal(t, "হ্যালো [1]", res.Text)
}

func TestRetryGivesUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	o := &OpenAI{Name: "groq", BaseURL: srv.URL, Model: "m", Retry: noSleep}
	_, err := o.Complete(context.Background(), userReq(TaskAsk, "q"))
	var h *HTTPError
	require.True(t, errors.As(err, &h))
	assert.Equal(t, 502, h.Status)
	assert.True(t, IsRetryable(err))
}

func TestBadRequestIsNotRetried(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	o := &OpenAI{Name: "groq", BaseURL: srv.URL, Model: "m", Retry: noSleep}
	_, err := o.Complete(context.Background(), userReq(TaskAsk, "q"))
	require.Error(t, err)
	assert.Equal(t, 1, calls)
	assert.False(t, IsRetryable(err))
}

func TestGemini(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "k", r.Header.Get("x-goog-api-key"))
		raw, _ := io.ReadAll(r.Body)
		assert.Contains(t, string(raw), `"systemInstruction"`)
		if strings.HasSuffix(r.URL.Path, ":streamGenerateContent") {
			assert.Equal(t, "sse", r.URL.Query().Get("alt"))
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"a\"}]}}]}\n\n")
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"b\"}]}}],\"usageMetadata\":{\"promptTokenCount\":4,\"candidatesTokenCount\":2}}\n\n")
			return
		}
		assert.Equal(t, "/v1beta/models/gemini-x:generateContent", r.URL.Path)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]}}]}`))
	}))
	defer srv.Close()
	g := &Gemini{BaseURL: srv.URL, Model: "gemini-x", APIKey: "k", Retry: noSleep}
	res, err := g.Complete(context.Background(), userReq(TaskAsk, "q"))
	require.NoError(t, err)
	assert.Equal(t, "ok", res.Text)

	res, err = g.Stream(context.Background(), userReq(TaskAsk, "q"), nil)
	require.NoError(t, err)
	assert.Equal(t, "ab", res.Text)
	assert.Equal(t, 4, res.TokensIn)
}

// TestKeyMatchesPython checks the replay key against a value computed with Python's
// json.dumps(sort_keys=True, separators=(",", ":"), ensure_ascii=False).
func TestKeyMatchesPython(t *testing.T) {
	key, err := Key("ollama", "qwen3:4b", "chapters-v1", []Message{
		{Role: RoleSystem, Content: "Rules <b> & co"},
		{Role: RoleUser, Content: `আজকের ক্লাস "loop"`},
	})
	require.NoError(t, err)
	assert.Equal(t, "855a4b9d2dedb8bfaf6ef256cd72044ba5c48261fcec76b4f4272357ed5af955", key)
}

func TestReplayRecordThenReplay(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	inner := Fake{Respond: func(Request) (string, error) { calls++; return "recorded", nil }}

	rec := &Replay{Inner: inner, Provider: "ollama", Model: "m", Mode: ModeRecord, Dir: dir}
	_, err := rec.Complete(context.Background(), userReq(TaskAsk, "q"))
	require.NoError(t, err)

	rep := &Replay{Inner: inner, Provider: "ollama", Model: "m", Mode: ModeReplay, Dir: dir}
	res, err := rep.Complete(context.Background(), userReq(TaskAsk, "q"))
	require.NoError(t, err)
	assert.Equal(t, "recorded", res.Text)
	assert.True(t, res.Cached)
	assert.Equal(t, 1, calls)

	_, err = rep.Complete(context.Background(), userReq(TaskAsk, "other question"))
	assert.ErrorIs(t, err, ErrReplayMiss)
	assert.False(t, IsRetryable(err))
	assert.Equal(t, 1, calls, "replay mode never calls the provider")
}

func TestFactory(t *testing.T) {
	p, err := New(Config{})
	require.NoError(t, err)
	assert.Equal(t, "fake", p.ID())

	_, err = New(Config{Provider: "groq"})
	assert.ErrorContains(t, err, "LLM_API_KEY")

	p, err = New(Config{Provider: "ollama"})
	require.NoError(t, err)
	assert.Equal(t, "ollama/qwen3:4b-instruct", p.ID())

	p, err = New(Config{Provider: "gemini", ReplayMode: ModeReplay, ReplayDir: t.TempDir()})
	require.NoError(t, err)
	assert.Equal(t, "gemini/gemini-2.5-flash", p.ID())

	_, err = New(Config{Provider: "paid-thing"})
	assert.Error(t, err)
	_, err = New(Config{ReplayMode: "bogus"})
	assert.Error(t, err)
}

func TestRetryAfterParsing(t *testing.T) {
	assert.Equal(t, 3*time.Second, parseRetryAfter("3"))
	assert.Equal(t, time.Duration(0), parseRetryAfter("nope"))
	assert.Equal(t, 5*time.Second, DefaultRetry.Delay(0, 5*time.Second))
	d := DefaultRetry.Delay(2, 0)
	assert.True(t, d >= 2*time.Second && d <= 4*time.Second, d)
}
