// Package store is the data layer. Repo has two implementations: Postgres (sqlc) for real
// runs and Memory for unit tests. Postgres is the source of truth (DESIGN.md section 2.3).
package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
)

// Errors.
var (
	ErrNotFound = errors.New("store: not found")
	// ErrConflict means a compare-and-set lost (the row changed state first).
	ErrConflict = errors.New("store: state changed by someone else")
)

// Video statuses.
const (
	VideoNew          = "new"
	VideoProcessing   = "processing"
	VideoReady        = "ready"
	VideoReadyPartial = "ready_partial"
	VideoFailed       = "failed"
)

// Video is a row of videos.
type Video struct {
	ID             uuid.UUID
	Title          string
	SourceSHA256   *string
	SourceKey      string
	SourceURL      *string
	Licence        string
	Attribution    *string
	DurationS      *float64
	Language       string
	ManifestKey    *string
	Status         string
	Visibility     string
	IdempotencyKey *string
	CreatedAt      time.Time
}

// NewVideo is the input to CreateVideo.
type NewVideo struct {
	Title          string
	SourceKey      string
	SourceURL      *string
	Licence        string
	Attribution    *string
	Visibility     string
	IdempotencyKey *string
}

// JobConfig is stored in jobs.config.
type JobConfig struct {
	ASRModel   string `json:"asr_model"`
	EmbedModel string `json:"embed_model"`
	Translate  bool   `json:"translate"`
	Chapters   bool   `json:"chapters"`
	Quiz       bool   `json:"quiz"`
}

// Step is a row of job_steps.
type Step struct {
	Name       string
	Seq        int
	Key        string
	State      jobstate.StepState
	Attempts   int
	StartedAt  *time.Time
	FinishedAt *time.Time
	Error      *string
}

// Job is a row of jobs with its steps (in pipeline order).
type Job struct {
	ID         uuid.UUID
	VideoID    uuid.UUID
	Pipeline   string
	Config     JobConfig
	State      jobstate.JobState
	Error      *string
	CreatedAt  time.Time
	FinishedAt *time.Time
	Steps      []Step
}

// Step returns the named step, or nil.
func (j *Job) Step(name string) *Step {
	for i := range j.Steps {
		if j.Steps[i].Name == name {
			return &j.Steps[i]
		}
	}
	return nil
}

// StepUpdate is a compare-and-set change of one step.
type StepUpdate struct {
	From       jobstate.StepState
	To         jobstate.StepState
	Key        string
	Attempts   int
	StartedAt  *time.Time
	FinishedAt *time.Time
	Error      *string
}

// Artifact is a cached step output (artifacts table).
type Artifact struct {
	StepKey   string
	ObjectKey string
	Bytes     int64
	Meta      json.RawMessage
}

// NewTranscript is the input to SaveTranscript.
type NewTranscript struct {
	VideoID   uuid.UUID
	Language  string
	Source    string
	ASRModel  *string
	DurationS float64
	Segments  []artifact.Segment
}

// Transcript is a transcript version with its segments.
type Transcript struct {
	ID        uuid.UUID
	VideoID   uuid.UUID
	Version   int
	Language  string
	Source    string
	ASRModel  *string
	VTTKey    *string
	DurationS float64
	CreatedAt time.Time
	Segments  []artifact.Segment
}

// Chunk is a RAG chunk row.
type Chunk struct {
	Idx        int
	StartS     float64
	EndS       float64
	Text       string
	TextNorm   string
	Lang       string
	SegStart   int
	SegEnd     int
	Embedding  []float32 // real size (EmbedDim values), not padded
	EmbedModel string
}

// ChapterSet is the stored chapters for a video.
type ChapterSet struct {
	TranscriptVersion int
	Model             string
	Chapters          []artifact.Chapter
}

// QuizSet is the stored quiz for a video.
type QuizSet struct {
	TranscriptVersion int
	Model             string
	Questions         []artifact.Question
}

// SearchFilter limits a search.
type SearchFilter struct {
	Query          string // normalised (strict) query text
	VideoID        *uuid.UUID
	Lang           *string
	IncludePrivate bool
	Limit          int
}

// Hit is one search result before fusion.
type Hit struct {
	VideoID    uuid.UUID
	SegmentIdx int // first segment of the hit (snapped start)
	ChunkIdx   int // -1 for segment hits
	StartS     float64
	EndS       float64
	Text       string
	Score      float64 // higher is better (FTS rank or 1 - cosine distance)
}

// QALog is one "ask" answer for the qa_log table.
type QALog struct {
	VideoID   uuid.UUID
	Question  string
	Answer    string
	Citations json.RawMessage
	NotFound  bool
	Model     string
	LatencyMS int
	TokensIn  int
	TokensOut int
}

// Repo is everything the API and the workers need from the database.
type Repo interface {
	CreateVideo(ctx context.Context, v NewVideo) (Video, error)
	GetVideo(ctx context.Context, id uuid.UUID) (Video, error)
	GetVideoByIdempotencyKey(ctx context.Context, key string) (Video, error)
	ListVideos(ctx context.Context, before time.Time, limit int, includeAll bool) ([]Video, error)
	SetVideoSource(ctx context.Context, id uuid.UUID, sha, key string, duration *float64) error
	SetVideoStatus(ctx context.Context, id uuid.UUID, status string) error
	SetVideoManifest(ctx context.Context, id uuid.UUID, key string) error
	SubtitleLangs(ctx context.Context, id uuid.UUID) ([]string, error)
	LatestJobID(ctx context.Context, videoID uuid.UUID) (*uuid.UUID, error)

	CreateJob(ctx context.Context, videoID uuid.UUID, pipeline string, cfg JobConfig, steps []string) (Job, error)
	GetJob(ctx context.Context, id uuid.UUID) (Job, error)
	ActiveJob(ctx context.Context, videoID uuid.UUID) (*Job, error)
	SetJobState(ctx context.Context, id uuid.UUID, from, to jobstate.JobState, errMsg *string, finishedAt *time.Time) error
	SetStep(ctx context.Context, jobID uuid.UUID, step string, u StepUpdate) error

	GetArtifact(ctx context.Context, stepKey string) (Artifact, error)
	PutArtifact(ctx context.Context, a Artifact) error

	SaveTranscript(ctx context.Context, t NewTranscript) (Transcript, error)
	CurrentTranscript(ctx context.Context, videoID uuid.UUID, lang string) (Transcript, error)
	SetTranscriptVTT(ctx context.Context, transcriptID uuid.UUID, key string) error

	ReplaceChunks(ctx context.Context, t Transcript, chunks []Chunk) error
	ListChunks(ctx context.Context, transcriptID uuid.UUID) ([]Chunk, error)
	ReplaceChapters(ctx context.Context, videoID uuid.UUID, set ChapterSet) error
	GetChapters(ctx context.Context, videoID uuid.UUID) (ChapterSet, error)
	ReplaceQuiz(ctx context.Context, videoID uuid.UUID, set QuizSet) error
	GetQuiz(ctx context.Context, videoID uuid.UUID) (QuizSet, error)

	SearchSegmentsText(ctx context.Context, f SearchFilter) ([]Hit, error)
	SearchChunksText(ctx context.Context, f SearchFilter) ([]Hit, error)
	SearchChunksVector(ctx context.Context, f SearchFilter, vec []float32, model string) ([]Hit, error)
	LogQA(ctx context.Context, q QALog) error
	Ping(ctx context.Context) error
}
