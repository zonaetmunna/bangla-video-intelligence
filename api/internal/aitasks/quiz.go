package aitasks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
)

const quizSystem = `You write multiple-choice questions about a Bangla lecture, in Bangla.
Rules:
- Return only JSON: {"questions":[{"chapter_idx":int,"question":string,"options":[string],"answer_idx":int,
  "explanation":string,"source_start_s":number,"source_end_s":number}]}.
- %d questions per chapter. 4 options each, exactly one correct. answer_idx is the 0-based index of it.
- source_start_s and source_end_s are the part of the chapter that answers the question.
- Only ask about what the lecture says.`

// maxChapterRunes keeps each chapter short enough for free-tier context windows.
const maxChapterRunes = 3000

// QuizRequest builds the LLM request for a quiz.
func QuizRequest(chapters []artifact.Chapter, segs []artifact.Segment, perChapter int) llm.Request {
	var b strings.Builder
	for _, c := range chapters {
		fmt.Fprintf(&b, "### Chapter %d [%.3f-%.3f]\n%s\n\n", c.Idx, c.StartS, c.EndS,
			textBetween(segs, c.StartS, c.EndS, maxChapterRunes))
	}
	return llm.Request{Task: llm.TaskQuiz, PromptVersion: QuizPrompt, JSON: true, Temperature: 0.3,
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: fmt.Sprintf(quizSystem, max(perChapter, 1))},
			{Role: llm.RoleUser, Content: b.String()},
		}}
}

// ParseQuiz checks every question and drops the bad ones. It fails only if none is usable.
func ParseQuiz(answer string, chapters []artifact.Chapter, segs []artifact.Segment) ([]artifact.Question, error) {
	raw, err := extractJSON(answer)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Questions []struct {
			ChapterIdx  *int     `json:"chapter_idx"`
			Question    string   `json:"question"`
			Options     []string `json:"options"`
			AnswerIdx   int      `json:"answer_idx"`
			Explanation string   `json:"explanation"`
			SourceStart *float64 `json:"source_start_s"`
			SourceEnd   *float64 `json:"source_end_s"`
		} `json:"questions"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	var out []artifact.Question
	for _, q := range parsed.Questions {
		ch, ok := findChapter(chapters, q.ChapterIdx, q.SourceStart)
		if !ok {
			continue
		}
		span := artifact.TimeSpan{StartS: ch.StartS, EndS: ch.EndS}
		if q.SourceStart != nil && q.SourceEnd != nil && *q.SourceEnd > *q.SourceStart {
			s := math.Max(*q.SourceStart, ch.StartS)
			e := math.Min(*q.SourceEnd, ch.EndS)
			if e > s {
				span = artifact.TimeSpan{StartS: artifact.Round3(snap(segs, s)), EndS: artifact.Round3(e)}
				if span.EndS <= span.StartS {
					span = artifact.TimeSpan{StartS: ch.StartS, EndS: ch.EndS}
				}
			}
		}
		opts := make([]string, 0, len(q.Options))
		for _, o := range q.Options {
			opts = append(opts, strings.TrimSpace(o))
		}
		lang := "bn"
		if normalize.Lang(q.Question) == "en" {
			lang = "en"
		}
		idx := ch.Idx
		item := artifact.Question{ID: fmt.Sprintf("q%d", len(out)+1), ChapterIdx: &idx,
			Question: strings.TrimSpace(q.Question), Lang: lang, Options: opts, AnswerIdx: q.AnswerIdx,
			Explanation: artifact.String(strings.TrimSpace(q.Explanation)), Source: span}
		if artifact.ValidateQuestion(item) == nil {
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no valid questions", ErrBadAnswer)
	}
	return out, nil
}

func findChapter(chs []artifact.Chapter, idx *int, start *float64) (artifact.Chapter, bool) {
	if idx != nil && *idx >= 0 && *idx < len(chs) {
		return chs[*idx], true
	}
	if start != nil {
		for _, c := range chs {
			if *start >= c.StartS && *start < c.EndS {
				return c, true
			}
		}
	}
	return artifact.Chapter{}, false
}

// Quiz asks the LLM and returns checked questions.
func Quiz(ctx context.Context, p llm.Provider, chapters []artifact.Chapter, segs []artifact.Segment, perChapter int) ([]artifact.Question, llm.Response, error) {
	res, err := p.Complete(ctx, QuizRequest(chapters, segs, perChapter))
	if err != nil {
		return nil, res, err
	}
	qs, err := ParseQuiz(res.Text, chapters, segs)
	return qs, res, err
}
