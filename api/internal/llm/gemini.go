package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Gemini talks to the Google AI Studio API (free tier, no card).
type Gemini struct {
	BaseURL string // default https://generativelanguage.googleapis.com
	Model   string
	APIKey  string
	HTTP    *http.Client
	Retry   RetryPolicy
}

// ID returns "gemini/model".
func (g *Gemini) ID() string { return "gemini/" + g.Model }

type gemPart struct {
	Text string `json:"text"`
}

type gemContent struct {
	Role  string    `json:"role,omitempty"`
	Parts []gemPart `json:"parts"`
}

type gemResponse struct {
	Candidates []struct {
		Content gemContent `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
	} `json:"usageMetadata"`
}

func (r gemResponse) text() string {
	var b strings.Builder
	for _, c := range r.Candidates {
		for _, p := range c.Content.Parts {
			b.WriteString(p.Text)
		}
		break
	}
	return b.String()
}

func (g *Gemini) build(req Request, stream bool) func() (*http.Request, error) {
	body := map[string]any{}
	var sys []gemPart
	var contents []gemContent
	for _, m := range req.Messages {
		switch m.Role {
		case RoleSystem:
			sys = append(sys, gemPart{Text: m.Content})
		case RoleAssistant:
			contents = append(contents, gemContent{Role: "model", Parts: []gemPart{{Text: m.Content}}})
		default:
			contents = append(contents, gemContent{Role: "user", Parts: []gemPart{{Text: m.Content}}})
		}
	}
	body["contents"] = contents
	if len(sys) > 0 {
		body["systemInstruction"] = gemContent{Parts: sys}
	}
	cfg := map[string]any{"temperature": req.Temperature}
	if req.MaxTokens > 0 {
		cfg["maxOutputTokens"] = req.MaxTokens
	}
	if req.JSON {
		cfg["responseMimeType"] = "application/json"
	}
	body["generationConfig"] = cfg
	payload, err := json.Marshal(body)

	method := "generateContent"
	if stream {
		method = "streamGenerateContent"
	}
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com"
	}
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:%s", base, url.PathEscape(g.Model), method)
	if stream {
		endpoint += "?alt=sse"
	}
	return func() (*http.Request, error) {
		if err != nil {
			return nil, err
		}
		r, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("x-goog-api-key", g.APIKey)
		return r, nil
	}
}

// Complete sends one generateContent request.
func (g *Gemini) Complete(ctx context.Context, req Request) (Response, error) {
	resp, err := g.Retry.do(ctx, g.client(), g.build(req, false))
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	var out gemResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Response{}, fmt.Errorf("llm gemini: decode: %w", err)
	}
	if len(out.Candidates) == 0 {
		return Response{}, fmt.Errorf("llm gemini: no candidates (blocked or empty answer)")
	}
	return Response{Text: out.text(), Model: g.ID(), TokensIn: out.UsageMetadata.PromptTokenCount,
		TokensOut: out.UsageMetadata.CandidatesTokenCount}, nil
}

// Stream uses streamGenerateContent with alt=sse.
func (g *Gemini) Stream(ctx context.Context, req Request, onToken func(string) error) (Response, error) {
	resp, err := g.Retry.do(ctx, g.client(), g.build(req, true))
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	res := Response{Model: g.ID()}
	var text strings.Builder
	err = readSSE(resp.Body, func(data string) (bool, error) {
		var chunk gemResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, fmt.Errorf("llm gemini: bad stream chunk: %w", err)
		}
		if chunk.UsageMetadata.PromptTokenCount > 0 {
			res.TokensIn = chunk.UsageMetadata.PromptTokenCount
			res.TokensOut = chunk.UsageMetadata.CandidatesTokenCount
		}
		if piece := chunk.text(); piece != "" {
			text.WriteString(piece)
			if onToken != nil {
				return false, onToken(piece)
			}
		}
		return false, nil
	})
	res.Text = text.String()
	return res, err
}

func (g *Gemini) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return http.DefaultClient
}
