// Package pipeline runs the video pipeline one step at a time (DESIGN.md section 3).
//
// Every step is idempotent: it has a step key (a hash of its inputs, config, model and code
// version). If the artifacts table already has the key, the step is "skipped" (cache hit) and
// only its cheap database side effects are re-applied. The queue package calls Runner.Run for
// each step; Run moves the job and step through the states in contracts/job-states.json.
package pipeline

import (
	"slices"
	"time"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// Step names (contracts/schemas/job.schema.json StepName).
const (
	Ingest         = "ingest"
	ExtractAudio   = "extract_audio"
	VAD            = "vad"
	Chunk          = "chunk"
	ASR            = "asr"
	Normalise      = "normalise"
	Align          = "align"
	WebVTT         = "webvtt"
	HLSPackage     = "hls_package"
	ManifestUpdate = "manifest_update"
	Embed          = "embed"
	Chapters       = "chapters"
	Translate      = "translate"
	Quiz           = "quiz"
	Index          = "index"
)

// Pipelines.
const (
	PipelineFull    = "full"
	PipelineReASR   = "reasr"
	PipelineReEmbed = "reembed"
)

// CodeVersion is part of every step key. Bump it when a step's output changes.
const CodeVersion = "pipeline-v1"

// AISteps may fail without failing the job (the job ends "ready_partial").
var AISteps = []string{Embed, Chapters, Translate, Quiz}

// IsAIStep reports whether a failed step only makes the job partial.
func IsAIStep(step string) bool { return slices.Contains(AISteps, step) }

// Steps returns the ordered steps for a pipeline. Chapters, translate and quiz follow the
// job config. Order follows contracts/job-states.json pipeline_order, with quiz before index.
func Steps(pipeline string, cfg store.JobConfig) []string {
	var steps []string
	switch pipeline {
	case PipelineReEmbed:
		return []string{Embed, Index}
	case PipelineReASR:
		steps = []string{ExtractAudio, VAD, Chunk, ASR, Normalise, Align, WebVTT, HLSPackage, ManifestUpdate, Embed}
	default:
		steps = []string{Ingest, ExtractAudio, VAD, Chunk, ASR, Normalise, Align, WebVTT, HLSPackage, ManifestUpdate, Embed}
	}
	if cfg.Chapters {
		steps = append(steps, Chapters)
	}
	if cfg.Translate {
		steps = append(steps, Translate)
	}
	if cfg.Chapters && cfg.Quiz {
		steps = append(steps, Quiz)
	}
	return append(steps, Index)
}

// Policy is the retry and timeout policy of a step (DESIGN.md section 3.4).
type Policy struct {
	MaxAttempts int
	Backoff     []time.Duration // delay before attempt 2, 3, ...; the last value repeats
	Timeout     time.Duration
	Queue       string // Asynq queue: media, asr or ai
}

// PolicyFor returns the policy of a step.
func PolicyFor(step string) Policy {
	switch step {
	case Ingest, ExtractAudio, HLSPackage:
		return Policy{MaxAttempts: 3, Backoff: []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute},
			Timeout: 30 * time.Minute, Queue: "media"}
	case VAD, ASR:
		return Policy{MaxAttempts: 4, Backoff: []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute},
			Timeout: 60 * time.Minute, Queue: "asr"}
	case Chapters, Translate, Quiz:
		return Policy{MaxAttempts: 5, Backoff: []time.Duration{20 * time.Second, time.Minute, 3 * time.Minute, 10 * time.Minute},
			Timeout: 15 * time.Minute, Queue: "ai"}
	case Embed:
		return Policy{MaxAttempts: 4, Backoff: []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute},
			Timeout: 30 * time.Minute, Queue: "asr"}
	default:
		return Policy{MaxAttempts: 3, Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute},
			Timeout: 15 * time.Minute, Queue: "media"}
	}
}

// Delay returns the wait before the next attempt after n failures (n starts at 1).
func (p Policy) Delay(n int) time.Duration {
	if len(p.Backoff) == 0 {
		return time.Minute
	}
	if n < 1 {
		n = 1
	}
	if n > len(p.Backoff) {
		n = len(p.Backoff)
	}
	return p.Backoff[n-1]
}
