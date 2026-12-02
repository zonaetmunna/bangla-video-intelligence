// Package aitasks builds the LLM prompts for chapters, quizzes and translations, and checks
// every answer before it is stored. A bad answer is an error (the step retries), never bad data.
package aitasks

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
)

// Prompt versions. Change one when its prompt text changes, so recorded answers are not reused.
const (
	ChaptersPrompt  = "chapters-v1"
	QuizPrompt      = "quiz-v1"
	TranslatePrompt = "translate-v1"
)

// ErrBadAnswer means the LLM answer could not be used.
var ErrBadAnswer = errors.New("aitasks: unusable LLM answer")

// extractJSON returns the JSON object or array inside text (models sometimes add code fences
// or a sentence around it).
func extractJSON(text string) (string, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	start := strings.IndexAny(text, "{[")
	if start < 0 {
		return "", fmt.Errorf("%w: no JSON in the answer", ErrBadAnswer)
	}
	closer := byte('}')
	if text[start] == '[' {
		closer = ']'
	}
	end := strings.LastIndexByte(text, closer)
	if end < start {
		return "", fmt.Errorf("%w: unterminated JSON", ErrBadAnswer)
	}
	return text[start : end+1], nil
}

// snap returns the start of the segment closest to t.
func snap(segs []artifact.Segment, t float64) float64 {
	i := sort.Search(len(segs), func(i int) bool { return segs[i].StartS >= t })
	best := -1
	for _, k := range []int{i - 1, i} {
		if k >= 0 && k < len(segs) && (best < 0 || math.Abs(segs[k].StartS-t) < math.Abs(segs[best].StartS-t)) {
			best = k
		}
	}
	if best < 0 {
		return t
	}
	return segs[best].StartS
}

// textBetween joins the text of segments that start in [start, end), cut to maxRunes.
func textBetween(segs []artifact.Segment, start, end float64, maxRunes int) string {
	var parts []string
	for _, s := range segs {
		if s.StartS >= start && s.StartS < end {
			parts = append(parts, s.Text)
		}
	}
	r := []rune(strings.Join(parts, " "))
	if maxRunes > 0 && len(r) > maxRunes {
		r = r[:maxRunes]
	}
	return string(r)
}

// windows merges segments into lines of about size seconds, "[start] text", for the
// chapters prompt. This keeps long lectures inside small context windows.
func windows(segs []artifact.Segment, size float64) []string {
	var lines []string
	var cur []string
	start := 0.0
	for i, s := range segs {
		if len(cur) == 0 {
			start = s.StartS
		}
		cur = append(cur, s.Text)
		if s.EndS-start >= size || i == len(segs)-1 {
			lines = append(lines, fmt.Sprintf("[%.3f] %s", start, strings.Join(cur, " ")))
			cur = nil
		}
	}
	return lines
}
