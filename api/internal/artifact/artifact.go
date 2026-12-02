// Package artifact holds the Go types for the JSON files in contracts/schemas.
// The API and the static demo exporter both write these shapes.
package artifact

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"time"
)

// SchemaVersion is the contract version this code writes.
const SchemaVersion = "1.0"

// Word is one word timestamp (Whisper only).
type Word struct {
	W      string   `json:"w"`
	StartS float64  `json:"start_s"`
	EndS   float64  `json:"end_s"`
	P      *float64 `json:"p,omitempty"`
}

// Segment is one subtitle-sized line. Same shape as transcript.schema.json#/$defs/Segment.
type Segment struct {
	Idx        int      `json:"idx"`
	StartS     float64  `json:"start_s"`
	EndS       float64  `json:"end_s"`
	Text       string   `json:"text"`
	TextNorm   string   `json:"text_norm,omitempty"`
	Lang       string   `json:"lang"`
	Confidence *float64 `json:"confidence"`
	AvgLogprob *float64 `json:"avg_logprob,omitempty"`
	Words      []Word   `json:"words,omitempty"`
}

// Transcript is transcript.{lang}.json.
type Transcript struct {
	SchemaVersion string    `json:"schema_version"`
	VideoID       string    `json:"video_id"`
	Language      string    `json:"language"`
	Version       int       `json:"version"`
	Source        string    `json:"source"`
	ASRModel      *string   `json:"asr_model"`
	DurationS     float64   `json:"duration_s"`
	CreatedAt     time.Time `json:"created_at"`
	Segments      []Segment `json:"segments"`
}

// Chapter is one entry of chapters.json.
type Chapter struct {
	Idx     int     `json:"idx"`
	StartS  float64 `json:"start_s"`
	EndS    float64 `json:"end_s"`
	TitleBn string  `json:"title_bn"`
	TitleEn *string `json:"title_en,omitempty"`
	Summary *string `json:"summary,omitempty"`
}

// Chapters is chapters.json.
type Chapters struct {
	SchemaVersion     string    `json:"schema_version"`
	VideoID           string    `json:"video_id"`
	TranscriptVersion int       `json:"transcript_version"`
	Model             string    `json:"model,omitempty"`
	Chapters          []Chapter `json:"chapters"`
}

// TimeSpan is [start_s, end_s).
type TimeSpan struct {
	StartS float64 `json:"start_s"`
	EndS   float64 `json:"end_s"`
}

// Question is one quiz question.
type Question struct {
	ID          string   `json:"id"`
	ChapterIdx  *int     `json:"chapter_idx,omitempty"`
	Question    string   `json:"question"`
	Lang        string   `json:"lang"`
	Options     []string `json:"options"`
	AnswerIdx   int      `json:"answer_idx"`
	Explanation *string  `json:"explanation,omitempty"`
	Source      TimeSpan `json:"source"`
}

// Quiz is quiz.json.
type Quiz struct {
	SchemaVersion     string     `json:"schema_version"`
	VideoID           string     `json:"video_id"`
	TranscriptVersion int        `json:"transcript_version"`
	Model             string     `json:"model,omitempty"`
	Questions         []Question `json:"questions"`
}

// VideoIDPattern is common.schema.json#/$defs/VideoId.
var VideoIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)

// Round3 rounds a time to milliseconds (the contract allows at most 3 decimals).
func Round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// ValidateSegments checks the transcript rules from CONTRACTS.md section 4.1:
// sorted, no overlap, end > start, idx 0..n-1, confidence in [0, 1].
func ValidateSegments(segs []Segment) error {
	prevEnd := 0.0
	for i, s := range segs {
		if s.Idx != i {
			return fmt.Errorf("segment %d: idx is %d, want %d", i, s.Idx, i)
		}
		if s.StartS < 0 || s.EndS <= s.StartS {
			return fmt.Errorf("segment %d: bad span [%v, %v)", i, s.StartS, s.EndS)
		}
		if s.StartS < prevEnd-1e-9 {
			return fmt.Errorf("segment %d: overlaps the previous segment", i)
		}
		if s.Text == "" {
			return fmt.Errorf("segment %d: empty text", i)
		}
		if s.Confidence != nil && (*s.Confidence < 0 || *s.Confidence > 1) {
			return fmt.Errorf("segment %d: confidence %v out of [0, 1]", i, *s.Confidence)
		}
		prevEnd = s.EndS
	}
	return nil
}

// ValidateChapters checks chapters.json rules: 1 to 15, sorted, valid spans.
func ValidateChapters(chs []Chapter) error {
	if len(chs) == 0 || len(chs) > 15 {
		return fmt.Errorf("need 1 to 15 chapters, got %d", len(chs))
	}
	for i, c := range chs {
		if c.Idx != i {
			return fmt.Errorf("chapter %d: idx is %d", i, c.Idx)
		}
		if c.TitleBn == "" {
			return fmt.Errorf("chapter %d: empty title_bn", i)
		}
		if c.EndS <= c.StartS {
			return fmt.Errorf("chapter %d: bad span", i)
		}
		if i > 0 && c.StartS < chs[i-1].StartS {
			return fmt.Errorf("chapter %d: not sorted", i)
		}
	}
	return nil
}

// ValidateQuestion checks one quiz question.
func ValidateQuestion(q Question) error {
	switch {
	case q.ID == "" || q.Question == "":
		return errors.New("empty id or question")
	case len(q.Options) < 2 || len(q.Options) > 6:
		return fmt.Errorf("need 2 to 6 options, got %d", len(q.Options))
	case q.AnswerIdx < 0 || q.AnswerIdx >= len(q.Options):
		return fmt.Errorf("answer_idx %d out of range", q.AnswerIdx)
	case q.Source.EndS <= q.Source.StartS:
		return errors.New("bad source span")
	case q.Lang != "bn" && q.Lang != "en":
		return fmt.Errorf("bad lang %q", q.Lang)
	}
	for _, o := range q.Options {
		if o == "" {
			return errors.New("empty option")
		}
	}
	return nil
}

// Float returns a pointer to v (for optional fields).
func Float(v float64) *float64 { return &v }

// String returns a pointer to s, or nil when s is empty.
func String(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
