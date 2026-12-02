// Package chunk cuts audio into ASR windows and transcripts into RAG chunks.
package chunk

import (
	"math"
	"strings"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
)

// Audio window limits (DESIGN.md section 3.1, step 4). Whisper's window is 30 s.
const (
	AudioMinS     = 15.0
	AudioMaxS     = 30.0
	AudioPaddingS = 0.2
)

// AudioWindows merges VAD speech regions into windows of up to 30 s (aim 15 to 30 s), cut only at silence,
// with 0.2 s padding. With no regions (VAD missing or 501) it falls back to fixed 30 s windows.
// A single region longer than 30 s is cut into 30 s pieces.
func AudioWindows(regions []artifact.TimeSpan, duration float64) []artifact.TimeSpan {
	if duration <= 0 {
		return nil
	}
	if len(regions) == 0 {
		return fixed(0, duration, AudioMaxS)
	}
	var out []artifact.TimeSpan
	var cur *artifact.TimeSpan
	for _, r := range regions {
		r.StartS = math.Max(0, r.StartS-AudioPaddingS)
		r.EndS = math.Min(duration, r.EndS+AudioPaddingS)
		if r.EndS <= r.StartS {
			continue
		}
		switch {
		case cur == nil:
			c := r
			cur = &c
		case r.EndS-cur.StartS <= AudioMaxS:
			cur.EndS = math.Max(cur.EndS, r.EndS)
		default:
			out = append(out, fixed(cur.StartS, cur.EndS, AudioMaxS)...)
			c := r
			c.StartS = math.Max(c.StartS, cur.EndS)
			cur = &c
		}
	}
	if cur != nil {
		out = append(out, fixed(cur.StartS, cur.EndS, AudioMaxS)...)
	}
	return out
}

func fixed(start, end, size float64) []artifact.TimeSpan {
	var out []artifact.TimeSpan
	for s := start; s < end-1e-6; s += size {
		out = append(out, artifact.TimeSpan{StartS: artifact.Round3(s), EndS: artifact.Round3(math.Min(s+size, end))})
	}
	return out
}

// TextOptions sets the RAG chunk window.
type TextOptions struct {
	MinS, MaxS, OverlapS float64
}

// DefaultText is the contract window: 45 to 60 s with 15 s overlap.
var DefaultText = TextOptions{MinS: 45, MaxS: 60, OverlapS: 15}

// Text is one RAG chunk. It always starts and ends on segment edges.
type Text struct {
	Idx      int
	StartS   float64
	EndS     float64
	Text     string
	TextNorm string
	SegStart int // first segment idx (inclusive)
	SegEnd   int // last segment idx (inclusive)
}

// TextChunks groups segments into overlapping windows. Segments must be sorted.
func TextChunks(segs []artifact.Segment, opt TextOptions) []Text {
	var out []Text
	i := 0
	for i < len(segs) {
		j := i
		for j+1 < len(segs) && segs[j+1].EndS-segs[i].StartS <= opt.MaxS &&
			segs[j].EndS-segs[i].StartS < opt.MinS {
			j++
		}
		out = append(out, build(len(out), segs[i:j+1]))
		if j == len(segs)-1 {
			break
		}
		// The next chunk starts at the first segment that begins at or after end - overlap.
		next := j + 1
		for k := i + 1; k <= j; k++ {
			if segs[k].StartS >= segs[j].EndS-opt.OverlapS {
				next = k
				break
			}
		}
		i = next
	}
	return out
}

func build(idx int, segs []artifact.Segment) Text {
	texts := make([]string, len(segs))
	norms := make([]string, len(segs))
	for k, s := range segs {
		texts[k] = s.Text
		norms[k] = s.TextNorm
	}
	return Text{
		Idx:      idx,
		StartS:   segs[0].StartS,
		EndS:     segs[len(segs)-1].EndS,
		Text:     strings.Join(texts, " "),
		TextNorm: strings.TrimSpace(strings.Join(norms, " ")),
		SegStart: segs[0].Idx,
		SegEnd:   segs[len(segs)-1].Idx,
	}
}
