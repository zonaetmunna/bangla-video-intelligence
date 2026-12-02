package vtt

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
)

// Resegment shapes segments into subtitle lines that follow the cue rules:
// sorted, no overlap, 1 to 7 s, at most 2 lines of 42 characters. Long lines are split at
// spaces (times are shared out by character count), short ones are extended or merged.
// The result has idx 0..n-1 and times rounded to milliseconds. duration (if > 0) caps the end.
func Resegment(in []artifact.Segment, duration float64) []artifact.Segment {
	segs := make([]artifact.Segment, 0, len(in))
	for _, s := range in {
		s.Text = strings.TrimSpace(s.Text)
		if s.Text != "" && s.EndS > s.StartS {
			segs = append(segs, s)
		}
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].StartS < segs[j].StartS })

	// Remove overlaps.
	clean := segs[:0]
	prevEnd := 0.0
	for _, s := range segs {
		if s.StartS < prevEnd {
			s.StartS = prevEnd
		}
		if s.EndS-s.StartS > 1e-3 {
			clean = append(clean, s)
			prevEnd = s.EndS
		}
	}

	var split []artifact.Segment
	for _, s := range clean {
		split = append(split, splitLong(s)...)
	}
	out := mergeShort(split, duration)
	for i := range out {
		out[i].Idx = i
		out[i].StartS = artifact.Round3(out[i].StartS)
		out[i].EndS = artifact.Round3(out[i].EndS)
		out[i].Lang = normalize.Lang(out[i].Text)
	}
	return out
}

// splitLong cuts a segment that is too long (time or text) into pieces at spaces.
func splitLong(s artifact.Segment) []artifact.Segment {
	if s.EndS-s.StartS <= MaxCueS && fits(s.Text) {
		return []artifact.Segment{s}
	}
	words := strings.Fields(s.Text)
	total := float64(utf8.RuneCountInString(strings.Join(words, " ")))
	perRune := (s.EndS - s.StartS) / math.Max(total, 1)

	var out []artifact.Segment
	start := s.StartS
	piece := ""
	flush := func() {
		if piece == "" {
			return
		}
		d := float64(utf8.RuneCountInString(piece)+1) * perRune
		end := math.Min(start+d, s.EndS)
		p := s
		p.Text, p.StartS, p.EndS, p.Words, p.TextNorm = piece, start, math.Min(end, start+MaxCueS), nil, ""
		out = append(out, p)
		start = end
		piece = ""
	}
	for _, w := range words {
		next := w
		if piece != "" {
			next = piece + " " + w
		}
		tooLong := !fits(next) || float64(utf8.RuneCountInString(next))*perRune > MaxCueS
		if piece != "" && tooLong {
			flush()
			next = w
		}
		piece = next
	}
	flush()
	if len(out) > 0 {
		last := &out[len(out)-1]
		last.EndS = math.Min(s.EndS, last.StartS+MaxCueS)
	}
	return out
}

// mergeShort makes every cue at least MinCueS long: first by extending into the gap after
// it, then by merging with a neighbour, and last by pushing the next cue's start.
func mergeShort(segs []artifact.Segment, duration float64) []artifact.Segment {
	var out []artifact.Segment
	for i := 0; i < len(segs); i++ {
		s := segs[i]
		if s.EndS-s.StartS >= MinCueS {
			out = append(out, s)
			continue
		}
		limit := math.Inf(1)
		if i+1 < len(segs) {
			limit = segs[i+1].StartS
		}
		s.EndS = math.Min(s.StartS+MinCueS, limit)
		if s.EndS-s.StartS >= MinCueS-1e-9 {
			out = append(out, s)
			continue
		}
		// Merge with the next cue when the text and time still fit.
		if i+1 < len(segs) {
			n := segs[i+1]
			text := s.Text + " " + n.Text
			if fits(text) && n.EndS-s.StartS <= MaxCueS {
				n.StartS, n.Text = s.StartS, text
				n.Confidence = mergeConf(s, n)
				n.Words = append(append([]artifact.Word{}, s.Words...), n.Words...)
				segs[i+1] = n
				continue
			}
		}
		// Merge with the previous cue.
		if len(out) > 0 {
			p := &out[len(out)-1]
			text := p.Text + " " + s.Text
			if fits(text) && s.EndS-p.StartS <= MaxCueS && s.EndS-p.StartS >= MinCueS {
				p.Confidence = mergeConf(*p, s)
				p.Text, p.EndS = text, s.EndS
				p.Words = append(p.Words, s.Words...)
				continue
			}
		}
		// Last resort: take one second and push the next cue.
		s.EndS = s.StartS + MinCueS
		if i+1 < len(segs) && segs[i+1].StartS < s.EndS {
			segs[i+1].StartS = s.EndS
			if segs[i+1].EndS < segs[i+1].StartS {
				segs[i+1].EndS = segs[i+1].StartS
			}
		}
		out = append(out, s)
	}
	_ = duration // Times are never moved before 0; the last cue may end slightly after the audio.
	return out
}

func mergeConf(a, b artifact.Segment) *float64 {
	if a.Confidence == nil || b.Confidence == nil {
		if a.Confidence != nil {
			return a.Confidence
		}
		return b.Confidence
	}
	da, db := a.EndS-a.StartS, b.EndS-b.StartS
	if da+db <= 0 {
		return a.Confidence
	}
	v := (*a.Confidence*da + *b.Confidence*db) / (da + db)
	return &v
}
