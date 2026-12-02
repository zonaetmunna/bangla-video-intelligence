package llm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Replay modes.
const (
	ModeOff    = "off"    // always call the provider
	ModeRecord = "record" // call the provider and save every answer
	ModeReplay = "replay" // only use saved answers; a missing one is an error, never a network call
	ModeAuto   = "auto"   // use a saved answer when there is one, else call and save
)

// Recording is one saved call (CONTRACTS.md section 10).
type Recording struct {
	Key           string          `json:"key"`
	Provider      string          `json:"provider"`
	Model         string          `json:"model"`
	PromptVersion string          `json:"prompt_version"`
	Request       json.RawMessage `json:"request"`
	Response      Response        `json:"response"`
	CreatedAt     time.Time       `json:"created_at"`
}

// Replay wraps a provider with a file cache in Dir (one JSON file per key).
type Replay struct {
	Inner    Provider
	Provider string // provider name in the key, for example "ollama"
	Model    string // model name in the key
	Mode     string
	Dir      string
	Now      func() time.Time
}

// ID returns the inner provider id.
func (r *Replay) ID() string { return r.Inner.ID() }

// Key is sha256(provider + model + prompt_version + canonical JSON of the messages).
// Canonical JSON: sorted keys, no spaces, no HTML escaping, UTF-8 as is (the same bytes as
// Python's json.dumps(sort_keys=True, separators=(",", ":"), ensure_ascii=False)).
func Key(provider, model, promptVersion string, msgs []Message) (string, error) {
	canon, err := canonicalMessages(msgs)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(provider + model + promptVersion + string(canon)))
	return hex.EncodeToString(sum[:]), nil
}

func canonicalMessages(msgs []Message) ([]byte, error) {
	// Struct field order is content, role: already sorted, which matches sort_keys.
	type canon struct {
		Content string `json:"content"`
		Role    string `json:"role"`
	}
	list := make([]canon, len(msgs))
	for i, m := range msgs {
		list[i] = canon{Content: m.Content, Role: m.Role}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(list); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Complete answers from the cache or the provider, depending on Mode.
func (r *Replay) Complete(ctx context.Context, req Request) (Response, error) {
	return r.run(ctx, req, func() (Response, error) { return r.Inner.Complete(ctx, req) }, nil)
}

// Stream answers from the cache (as one token) or streams from the provider.
func (r *Replay) Stream(ctx context.Context, req Request, onToken func(string) error) (Response, error) {
	return r.run(ctx, req, func() (Response, error) { return r.Inner.Stream(ctx, req, onToken) }, onToken)
}

func (r *Replay) run(_ context.Context, req Request, call func() (Response, error), onToken func(string) error) (Response, error) {
	if r.Mode == "" || r.Mode == ModeOff {
		return call()
	}
	key, err := Key(r.Provider, r.Model, req.PromptVersion, req.Messages)
	if err != nil {
		return Response{}, err
	}
	path := filepath.Join(r.Dir, key+".json")
	if r.Mode == ModeReplay || r.Mode == ModeAuto {
		rec, err := load(path)
		switch {
		case err == nil:
			res := rec.Response
			res.Cached = true
			if onToken != nil {
				if err := onToken(res.Text); err != nil {
					return res, err
				}
			}
			return res, nil
		case errors.Is(err, os.ErrNotExist) && r.Mode == ModeReplay:
			return Response{}, fmt.Errorf("%w: key %s (task %s)", ErrReplayMiss, key, req.Task)
		case !errors.Is(err, os.ErrNotExist):
			return Response{}, err
		}
	}
	res, err := call()
	if err != nil {
		return res, err
	}
	return res, r.save(path, key, req, res)
}

func load(path string) (Recording, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Recording{}, err
	}
	var rec Recording
	if err := json.Unmarshal(raw, &rec); err != nil {
		return Recording{}, fmt.Errorf("llm replay %s: %w", path, err)
	}
	return rec, nil
}

func (r *Replay) save(path, key string, req Request, res Response) error {
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	reqJSON, err := json.Marshal(map[string]any{"task": req.Task, "messages": req.Messages, "json": req.JSON,
		"temperature": req.Temperature})
	if err != nil {
		return err
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	rec := Recording{Key: key, Provider: r.Provider, Model: r.Model, PromptVersion: req.PromptVersion,
		Request: reqJSON, Response: res, CreatedAt: now().UTC()}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ValidMode reports whether m is a replay mode.
func ValidMode(m string) bool {
	switch strings.ToLower(m) {
	case "", ModeOff, ModeRecord, ModeReplay, ModeAuto:
		return true
	}
	return false
}
