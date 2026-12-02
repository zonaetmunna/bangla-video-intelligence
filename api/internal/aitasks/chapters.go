package aitasks

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
)

const chaptersSystem = `You split a Bangla lecture transcript into chapters.
Rules:
- Return only JSON: {"chapters":[{"start_s":number,"title_bn":string,"title_en":string,"summary":string}]}.
- 3 to 15 chapters, sorted by start_s. The first chapter starts at the first line.
- start_s must be one of the [seconds] marks in the transcript.
- title_bn is a short Bangla title (at most 8 words). title_en is its English translation.
- summary is one Bangla sentence. Do not invent content that is not in the transcript.`

// ChaptersRequest builds the LLM request for chapters.
func ChaptersRequest(segs []artifact.Segment, duration float64) llm.Request {
	user := fmt.Sprintf("Lecture length: %.0f seconds.\nTranscript:\n%s", duration, strings.Join(windows(segs, 30), "\n"))
	return llm.Request{Task: llm.TaskChapters, PromptVersion: ChaptersPrompt, JSON: true, Temperature: 0.2,
		Messages: []llm.Message{{Role: llm.RoleSystem, Content: chaptersSystem}, {Role: llm.RoleUser, Content: user}}}
}

// ParseChapters checks the answer: every start is snapped to a segment start, sorted,
// de-duplicated, inside the duration, and at most 15 chapters.
func ParseChapters(answer string, segs []artifact.Segment, duration float64) ([]artifact.Chapter, error) {
	if len(segs) == 0 {
		return nil, fmt.Errorf("%w: no segments", ErrBadAnswer)
	}
	raw, err := extractJSON(answer)
	if err != nil {
		return nil, err
	}
	type item struct {
		StartS  float64 `json:"start_s"`
		TitleBn string  `json:"title_bn"`
		TitleEn string  `json:"title_en"`
		Summary string  `json:"summary"`
	}
	var wrapped struct {
		Chapters []item `json:"chapters"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapped); err != nil || wrapped.Chapters == nil {
		var list []item
		if err2 := json.Unmarshal([]byte(raw), &list); err2 != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadAnswer, err)
		}
		wrapped.Chapters = list
	}
	end := duration
	if last := segs[len(segs)-1].EndS; last > end {
		end = last
	}
	byStart := map[float64]item{}
	for _, it := range wrapped.Chapters {
		it.TitleBn = strings.TrimSpace(it.TitleBn)
		if it.TitleBn == "" || it.StartS < 0 || it.StartS >= end {
			continue
		}
		s := snap(segs, it.StartS)
		if _, dup := byStart[s]; !dup {
			byStart[s] = it
		}
	}
	if len(byStart) == 0 {
		return nil, fmt.Errorf("%w: no usable chapters", ErrBadAnswer)
	}
	starts := make([]float64, 0, len(byStart))
	for s := range byStart {
		starts = append(starts, s)
	}
	sort.Float64s(starts)
	if len(starts) > 15 {
		starts = starts[:15]
	}
	// The first chapter always starts at the first segment.
	if first := segs[0].StartS; starts[0] != first {
		byStart[first] = byStart[starts[0]]
		starts[0] = first
	}
	out := make([]artifact.Chapter, len(starts))
	for i, s := range starts {
		it := byStart[s]
		e := end
		if i+1 < len(starts) {
			e = starts[i+1]
		}
		out[i] = artifact.Chapter{Idx: i, StartS: artifact.Round3(s), EndS: artifact.Round3(e), TitleBn: it.TitleBn,
			TitleEn: artifact.String(strings.TrimSpace(it.TitleEn)), Summary: artifact.String(strings.TrimSpace(it.Summary))}
	}
	if err := artifact.ValidateChapters(out); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	return out, nil
}

// Chapters asks the LLM and returns checked chapters.
func Chapters(ctx context.Context, p llm.Provider, segs []artifact.Segment, duration float64) ([]artifact.Chapter, llm.Response, error) {
	res, err := p.Complete(ctx, ChaptersRequest(segs, duration))
	if err != nil {
		return nil, res, err
	}
	chs, err := ParseChapters(res.Text, segs, duration)
	return chs, res, err
}
