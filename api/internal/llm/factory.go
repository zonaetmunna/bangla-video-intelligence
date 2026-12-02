package llm

import (
	"fmt"
	"net/http"
	"time"
)

// Config selects a provider (env LLM_PROVIDER, LLM_BASE_URL, LLM_MODEL, LLM_API_KEY,
// LLM_REPLAY_MODE, LLM_REPLAY_DIR).
type Config struct {
	Provider   string
	BaseURL    string
	Model      string
	APIKey     string
	ReplayMode string
	ReplayDir  string
	Timeout    time.Duration
}

type preset struct {
	baseURL  string
	model    string
	needsKey bool
}

// Presets for the free providers. Free tiers change often; check limits on sign-up.
var presets = map[string]preset{
	"ollama":            {baseURL: "http://localhost:11434/v1", model: "qwen3:4b-instruct"},
	"groq":              {baseURL: "https://api.groq.com/openai/v1", model: "llama-3.1-8b-instant", needsKey: true},
	"github":            {baseURL: "https://models.github.ai/inference", model: "openai/gpt-4.1-mini", needsKey: true},
	"openai_compatible": {},
	"gemini":            {baseURL: "https://generativelanguage.googleapis.com", model: "gemini-2.5-flash", needsKey: true},
}

// New builds the provider from cfg, wrapped in the replay cache when a mode is set.
func New(cfg Config) (Provider, error) {
	if !ValidMode(cfg.ReplayMode) {
		return nil, fmt.Errorf("llm: unknown replay mode %q", cfg.ReplayMode)
	}
	name := cfg.Provider
	if name == "" {
		name = "fake"
	}
	var p Provider
	model := cfg.Model
	if name == "fake" {
		p, model = Fake{}, "fake"
	} else {
		pre, ok := presets[name]
		if !ok {
			return nil, fmt.Errorf("llm: unknown provider %q (fake, ollama, gemini, github, groq, openai_compatible)", name)
		}
		base := firstNonEmpty(cfg.BaseURL, pre.baseURL)
		model = firstNonEmpty(cfg.Model, pre.model)
		if base == "" || model == "" {
			return nil, fmt.Errorf("llm: provider %s needs LLM_BASE_URL and LLM_MODEL", name)
		}
		if pre.needsKey && cfg.APIKey == "" && cfg.ReplayMode != ModeReplay {
			return nil, fmt.Errorf("llm: provider %s needs LLM_API_KEY (free tier key, never a card)", name)
		}
		timeout := cfg.Timeout
		if timeout == 0 {
			timeout = 2 * time.Minute
		}
		client := &http.Client{Timeout: timeout}
		if name == "gemini" {
			p = &Gemini{BaseURL: base, Model: model, APIKey: cfg.APIKey, HTTP: client, Retry: DefaultRetry}
		} else {
			p = &OpenAI{Name: name, BaseURL: base, Model: model, APIKey: cfg.APIKey, HTTP: client, Retry: DefaultRetry}
		}
	}
	if cfg.ReplayMode == "" || cfg.ReplayMode == ModeOff {
		return p, nil
	}
	if cfg.ReplayDir == "" {
		return nil, fmt.Errorf("llm: LLM_REPLAY_DIR is needed with replay mode %q", cfg.ReplayMode)
	}
	return &Replay{Inner: p, Provider: name, Model: model, Mode: cfg.ReplayMode, Dir: cfg.ReplayDir}, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
