package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// OpenAI talks to any OpenAI-compatible /chat/completions endpoint:
// Ollama (http://localhost:11434/v1), Groq, GitHub Models, or another server.
type OpenAI struct {
	Name    string // provider name used in ID(), for example "ollama"
	BaseURL string
	Model   string
	APIKey  string
	HTTP    *http.Client
	Retry   RetryPolicy
}

// ID returns "name/model".
func (o *OpenAI) ID() string { return o.Name + "/" + o.Model }

type oaRequest struct {
	Model          string            `json:"model"`
	Messages       []Message         `json:"messages"`
	Temperature    float64           `json:"temperature"`
	MaxTokens      int               `json:"max_tokens,omitempty"`
	Stream         bool              `json:"stream,omitempty"`
	ResponseFormat map[string]string `json:"response_format,omitempty"`
}

type oaUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func (o *OpenAI) build(req Request, stream bool) func() (*http.Request, error) {
	body := oaRequest{Model: o.Model, Messages: req.Messages, Temperature: req.Temperature,
		MaxTokens: req.MaxTokens, Stream: stream}
	if req.JSON {
		body.ResponseFormat = map[string]string{"type": "json_object"}
	}
	payload, err := json.Marshal(body)
	return func() (*http.Request, error) {
		if err != nil {
			return nil, err
		}
		r, err := http.NewRequest(http.MethodPost, strings.TrimRight(o.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		if o.APIKey != "" {
			r.Header.Set("Authorization", "Bearer "+o.APIKey)
		}
		if stream {
			r.Header.Set("Accept", "text/event-stream")
		}
		return r, nil
	}
}

// Complete sends one non-streaming request.
func (o *OpenAI) Complete(ctx context.Context, req Request) (Response, error) {
	resp, err := o.Retry.do(ctx, o.client(), o.build(req, false))
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	var out struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
		Usage oaUsage `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Response{}, fmt.Errorf("llm %s: decode: %w", o.Name, err)
	}
	if len(out.Choices) == 0 {
		return Response{}, fmt.Errorf("llm %s: no choices in the answer", o.Name)
	}
	return Response{Text: out.Choices[0].Message.Content, Model: o.ID(),
		TokensIn: out.Usage.PromptTokens, TokensOut: out.Usage.CompletionTokens}, nil
}

// Stream reads server-sent events ("data: {...}", ends with "data: [DONE]").
func (o *OpenAI) Stream(ctx context.Context, req Request, onToken func(string) error) (Response, error) {
	resp, err := o.Retry.do(ctx, o.client(), o.build(req, true))
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	res := Response{Model: o.ID()}
	var text strings.Builder
	err = readSSE(resp.Body, func(data string) (bool, error) {
		if data == "[DONE]" {
			return true, nil
		}
		var chunk struct {
			Choices []struct {
				Delta Message `json:"delta"`
			} `json:"choices"`
			Usage *oaUsage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, fmt.Errorf("llm %s: bad stream chunk: %w", o.Name, err)
		}
		if chunk.Usage != nil {
			res.TokensIn, res.TokensOut = chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			piece := chunk.Choices[0].Delta.Content
			text.WriteString(piece)
			if onToken != nil {
				if err := onToken(piece); err != nil {
					return false, err
				}
			}
		}
		return false, nil
	})
	res.Text = text.String()
	return res, err
}

func (o *OpenAI) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return http.DefaultClient
}

// readSSE calls fn with each "data:" payload until fn says stop or the body ends.
func readSSE(body io.Reader, fn func(data string) (stop bool, err error)) error {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		stop, err := fn(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		if err != nil || stop {
			return err
		}
	}
	return sc.Err()
}
