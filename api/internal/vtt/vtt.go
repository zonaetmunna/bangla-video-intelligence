// Package vtt writes WebVTT files that follow CONTRACTS.md section 5, and shapes transcript
// segments into subtitle-sized lines first (Resegment), because cue id = segment idx.
package vtt

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
)

// Cue rules.
const (
	MaxLineChars = 42
	MaxLines     = 2
	MinCueS      = 1.0
	MaxCueS      = 7.0
)

// Options for Build.
type Options struct {
	// TimestampMap adds the X-TIMESTAMP-MAP line used by HLS. Side-loaded files skip it.
	TimestampMap bool
	// MPEGTS is the first video PTS of the HLS segments (90 kHz clock).
	MPEGTS int64
}

// Build writes one cue per segment. It returns an error if a segment breaks a cue rule;
// run Resegment first.
func Build(segs []artifact.Segment, opt Options) (string, error) {
	var b strings.Builder
	b.WriteString("WEBVTT\n")
	if opt.TimestampMap {
		fmt.Fprintf(&b, "X-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:%d\n", opt.MPEGTS)
	}
	prevEnd := 0.0
	for i, s := range segs {
		if s.Idx != i {
			return "", fmt.Errorf("cue %d: idx is %d", i, s.Idx)
		}
		dur := s.EndS - s.StartS
		if s.StartS < prevEnd-1e-9 {
			return "", fmt.Errorf("cue %d overlaps the previous cue", i)
		}
		if dur < MinCueS-1e-9 || dur > MaxCueS+1e-9 {
			return "", fmt.Errorf("cue %d lasts %.3f s (allowed %v to %v)", i, dur, MinCueS, MaxCueS)
		}
		lines := Wrap(Escape(s.Text), MaxLineChars)
		if len(lines) < 1 || len(lines) > MaxLines {
			return "", fmt.Errorf("cue %d needs %d lines (allowed 1 to %d)", i, len(lines), MaxLines)
		}
		fmt.Fprintf(&b, "\n%d\n%s --> %s\n%s\n", s.Idx, FormatTime(s.StartS), FormatTime(s.EndS),
			strings.Join(lines, "\n"))
		prevEnd = s.EndS
	}
	return b.String(), nil
}

// FormatTime turns 83.4 into "00:01:23.400".
func FormatTime(sec float64) string {
	ms := int64(math.Round(sec * 1000))
	h := ms / 3_600_000
	m := (ms % 3_600_000) / 60_000
	s := (ms % 60_000) / 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms%1000)
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// Escape makes text safe for a cue payload (no tags).
func Escape(s string) string { return escaper.Replace(s) }

// Wrap breaks text into lines of at most max characters, only at spaces. A single word longer
// than max (rare, for example a URL) is cut, because a cue must still be valid.
func Wrap(text string, max int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(text) {
		for utf8.RuneCountInString(w) > max {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			r := []rune(w)
			lines = append(lines, string(r[:max]))
			w = string(r[max:])
		}
		next := w
		if line != "" {
			next = line + " " + w
		}
		if utf8.RuneCountInString(next) <= max {
			line = next
			continue
		}
		lines = append(lines, line)
		line = w
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// fits reports whether text fits in one cue (at most MaxLines lines).
func fits(text string) bool {
	return len(Wrap(Escape(text), MaxLineChars)) <= MaxLines
}

var timeLine = regexp.MustCompile(`^(\d{2}):(\d{2}):(\d{2})\.(\d{3}) --> (\d{2}):(\d{2}):(\d{2})\.(\d{3})$`)

// Validate checks a WebVTT file against the contract rules (the same checks as
// contracts/tests/test_webvtt.py).
func Validate(text string) error {
	blocks := strings.Split(strings.TrimSpace(text), "\n\n")
	if !strings.HasPrefix(blocks[0], "WEBVTT") {
		return errors.New("missing WEBVTT header")
	}
	prevEnd := 0.0
	for i, block := range blocks[1:] {
		lines := strings.Split(block, "\n")
		if len(lines) < 3 {
			return fmt.Errorf("cue %d: too few lines", i)
		}
		if lines[0] != strconv.Itoa(i) {
			return fmt.Errorf("cue %d: id is %q", i, lines[0])
		}
		m := timeLine.FindStringSubmatch(lines[1])
		if m == nil {
			return fmt.Errorf("cue %d: bad time line %q", i, lines[1])
		}
		start, end := parseTime(m[1:5]), parseTime(m[5:9])
		if start < prevEnd || end <= start {
			return fmt.Errorf("cue %d: overlaps or empty", i)
		}
		if d := end - start; d < MinCueS-1e-9 || d > MaxCueS+1e-9 {
			return fmt.Errorf("cue %d: lasts %.3f s", i, d)
		}
		payload := lines[2:]
		if len(payload) > MaxLines {
			return fmt.Errorf("cue %d: %d lines", i, len(payload))
		}
		for _, l := range payload {
			if utf8.RuneCountInString(l) > MaxLineChars {
				return fmt.Errorf("cue %d: line longer than %d characters", i, MaxLineChars)
			}
			if strings.ContainsAny(l, "<>") {
				return fmt.Errorf("cue %d: unescaped tag characters", i)
			}
		}
		prevEnd = end
	}
	return nil
}

func parseTime(p []string) float64 {
	h, _ := strconv.Atoi(p[0])
	m, _ := strconv.Atoi(p[1])
	s, _ := strconv.Atoi(p[2])
	ms, _ := strconv.Atoi(p[3])
	return float64(h*3600+m*60+s) + float64(ms)/1000
}

// Fit shortens text so it fits one cue (2 lines of 42 characters), cutting at a space and
// adding "…". Used for translations, which must keep the Bangla cue times.
func Fit(text string) string {
	words := strings.Fields(text)
	if fits(strings.Join(words, " ")) {
		return strings.Join(words, " ")
	}
	for n := len(words) - 1; n > 0; n-- {
		cand := strings.Join(words[:n], " ") + "…"
		if fits(cand) {
			return cand
		}
	}
	r := []rune(strings.Join(words, " "))
	return string(r[:MaxLineChars-1]) + "…"
}
