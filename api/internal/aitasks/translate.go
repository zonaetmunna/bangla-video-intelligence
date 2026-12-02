package aitasks

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
)

// TranslateBatch is the number of cues per LLM call (DESIGN.md: about 40).
const TranslateBatch = 40

const translateSystem = `You translate Bangla lecture subtitles into simple English.
Rules:
- Return only JSON: {"items":[{"idx":int,"text":string}]}, one item for every input item, same idx.
- Keep English technical words (for example "loop", "array") as they are.
- Translate each line on its own. Keep it short enough for a subtitle.`

// TranslateRequest builds the request for one batch.
func TranslateRequest(batch []artifact.Segment) (llm.Request, error) {
	type item struct {
		Idx  int    `json:"idx"`
		Text string `json:"text"`
	}
	items := make([]item, len(batch))
	for i, s := range batch {
		items[i] = item{Idx: s.Idx, Text: s.Text}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return llm.Request{}, err
	}
	return llm.Request{Task: llm.TaskTranslate, PromptVersion: TranslatePrompt, JSON: true, Temperature: 0.1,
		Messages: []llm.Message{{Role: llm.RoleSystem, Content: translateSystem},
			{Role: llm.RoleUser, Content: "Translate these subtitle lines:\n" + string(raw)}}}, nil
}

// ParseTranslation maps the answer back to the batch. Every idx must be present.
func ParseTranslation(answer string, batch []artifact.Segment) ([]artifact.Segment, error) {
	raw, err := extractJSON(answer)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Items []struct {
			Idx  int    `json:"idx"`
			Text string `json:"text"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	byIdx := map[int]string{}
	for _, it := range parsed.Items {
		if t := strings.TrimSpace(it.Text); t != "" {
			byIdx[it.Idx] = t
		}
	}
	out := make([]artifact.Segment, len(batch))
	for i, s := range batch {
		text, ok := byIdx[s.Idx]
		if !ok {
			return nil, fmt.Errorf("%w: missing translation for idx %d", ErrBadAnswer, s.Idx)
		}
		out[i] = artifact.Segment{Idx: s.Idx, StartS: s.StartS, EndS: s.EndS, Text: normalize.Display(text),
			TextNorm: normalize.Strict(text), Lang: "en", Confidence: nil}
	}
	return out, nil
}

// Translate translates all segments in batches. Times and idx stay the same.
func Translate(ctx context.Context, p llm.Provider, segs []artifact.Segment) ([]artifact.Segment, []llm.Response, error) {
	var out []artifact.Segment
	var responses []llm.Response
	for start := 0; start < len(segs); start += TranslateBatch {
		batch := segs[start:min(start+TranslateBatch, len(segs))]
		req, err := TranslateRequest(batch)
		if err != nil {
			return nil, responses, err
		}
		res, err := p.Complete(ctx, req)
		if err != nil {
			return nil, responses, err
		}
		responses = append(responses, res)
		tr, err := ParseTranslation(res.Text, batch)
		if err != nil {
			return nil, responses, err
		}
		out = append(out, tr...)
	}
	return out, responses, nil
}
