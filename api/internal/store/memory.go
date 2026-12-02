package store

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
)

// Memory is an in-memory Repo for unit tests. Text search is a simple token match, not
// Postgres full-text search, so ranking differs a little from production.
type Memory struct {
	mu          sync.Mutex
	now         func() time.Time
	videos      map[uuid.UUID]Video
	jobs        map[uuid.UUID]Job
	artifacts   map[string]Artifact
	transcripts []Transcript
	chunks      map[uuid.UUID][]Chunk
	chapters    map[uuid.UUID]ChapterSet
	quizzes     map[uuid.UUID]QuizSet
	QA          []QALog
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	n := 0
	return &Memory{
		// A strictly increasing clock keeps ordering stable in tests.
		now:       func() time.Time { n++; return base.Add(time.Duration(n) * time.Second) },
		videos:    map[uuid.UUID]Video{},
		jobs:      map[uuid.UUID]Job{},
		artifacts: map[string]Artifact{},
		chunks:    map[uuid.UUID][]Chunk{},
		chapters:  map[uuid.UUID]ChapterSet{},
		quizzes:   map[uuid.UUID]QuizSet{},
	}
}

// UseClock replaces the test clock, for example with time.Now when the store backs a real run
// (cmd/process). Each call still returns a strictly later time than the one before.
func (m *Memory) UseClock(now func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var last time.Time
	m.now = func() time.Time {
		t := now().UTC()
		if !t.After(last) {
			t = last.Add(time.Microsecond)
		}
		last = t
		return t
	}
}

// Ping always works.
func (m *Memory) Ping(context.Context) error { return nil }

// CreateVideo inserts a video. A repeated idempotency key is a conflict, like the DB.
func (m *Memory) CreateVideo(_ context.Context, v NewVideo) (Video, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v.IdempotencyKey != nil {
		for _, old := range m.videos {
			if old.IdempotencyKey != nil && *old.IdempotencyKey == *v.IdempotencyKey {
				return Video{}, ErrConflict
			}
		}
	}
	vis := v.Visibility
	if vis == "" {
		vis = "private"
	}
	row := Video{ID: uuid.New(), Title: v.Title, SourceKey: v.SourceKey, SourceURL: v.SourceURL,
		Licence: v.Licence, Attribution: v.Attribution, Language: "bn", Status: VideoNew,
		Visibility: vis, IdempotencyKey: v.IdempotencyKey, CreatedAt: m.now()}
	m.videos[row.ID] = row
	return row, nil
}

// GetVideo returns a video or ErrNotFound.
func (m *Memory) GetVideo(_ context.Context, id uuid.UUID) (Video, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.videos[id]
	if !ok {
		return Video{}, ErrNotFound
	}
	return v, nil
}

// GetVideoByIdempotencyKey finds a video by its creation key.
func (m *Memory) GetVideoByIdempotencyKey(_ context.Context, key string) (Video, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.videos {
		if v.IdempotencyKey != nil && *v.IdempotencyKey == key {
			return v, nil
		}
	}
	return Video{}, ErrNotFound
}

// ListVideos pages by created_at, newest first.
func (m *Memory) ListVideos(_ context.Context, before time.Time, limit int, includeAll bool) ([]Video, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Video
	for _, v := range m.videos {
		if v.CreatedAt.Before(before) && (includeAll || v.Visibility == "public") {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) updateVideo(id uuid.UUID, fn func(*Video)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.videos[id]
	if !ok {
		return ErrNotFound
	}
	fn(&v)
	m.videos[id] = v
	return nil
}

// SetVideoSource records the checked upload.
func (m *Memory) SetVideoSource(_ context.Context, id uuid.UUID, sha, key string, d *float64) error {
	return m.updateVideo(id, func(v *Video) { v.SourceSHA256, v.SourceKey, v.DurationS = &sha, key, d })
}

// SetVideoStatus sets videos.status.
func (m *Memory) SetVideoStatus(_ context.Context, id uuid.UUID, status string) error {
	return m.updateVideo(id, func(v *Video) { v.Status = status })
}

// SetVideoManifest flips the manifest pointer.
func (m *Memory) SetVideoManifest(_ context.Context, id uuid.UUID, key string) error {
	return m.updateVideo(id, func(v *Video) { v.ManifestKey = &key })
}

// SubtitleLangs lists languages with a current VTT.
func (m *Memory) SubtitleLangs(_ context.Context, id uuid.UUID) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for _, t := range m.transcripts {
		if t.VideoID == id && t.VTTKey != nil && m.isCurrent(t) {
			out = append(out, t.Language)
		}
	}
	sort.Strings(out)
	return out, nil
}

// LatestJobID returns the newest job of a video, or nil.
func (m *Memory) LatestJobID(_ context.Context, videoID uuid.UUID) (*uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *Job
	for _, j := range m.jobs {
		if j.VideoID == videoID && (best == nil || j.CreatedAt.After(best.CreatedAt)) {
			j := j
			best = &j
		}
	}
	if best == nil {
		return nil, nil
	}
	return &best.ID, nil
}

// CreateJob inserts a job and its pending steps.
func (m *Memory) CreateJob(_ context.Context, videoID uuid.UUID, pipeline string, cfg JobConfig, steps []string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.videos[videoID]; !ok {
		return Job{}, ErrNotFound
	}
	j := Job{ID: uuid.New(), VideoID: videoID, Pipeline: pipeline, Config: cfg, State: jobstate.JobQueued, CreatedAt: m.now()}
	for i, s := range steps {
		j.Steps = append(j.Steps, Step{Name: s, Seq: i, State: jobstate.StepPending})
	}
	m.jobs[j.ID] = j
	return cloneJob(j), nil
}

// GetJob returns a copy of a job.
func (m *Memory) GetJob(_ context.Context, id uuid.UUID) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return Job{}, ErrNotFound
	}
	return cloneJob(j), nil
}

// ActiveJob returns the running or queued job of a video, or nil.
func (m *Memory) ActiveJob(_ context.Context, videoID uuid.UUID) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.VideoID == videoID && !j.State.IsFinal() {
			c := cloneJob(j)
			return &c, nil
		}
	}
	return nil, nil
}

// SetJobState is compare-and-set on the job state.
func (m *Memory) SetJobState(_ context.Context, id uuid.UUID, from, to jobstate.JobState, errMsg *string, fin *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return ErrNotFound
	}
	if j.State != from {
		return ErrConflict
	}
	j.State, j.Error, j.FinishedAt = to, errMsg, fin
	m.jobs[id] = j
	return nil
}

// SetStep is compare-and-set on one step.
func (m *Memory) SetStep(_ context.Context, jobID uuid.UUID, step string, u StepUpdate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobID]
	if !ok {
		return ErrNotFound
	}
	s := j.Step(step)
	if s == nil {
		return ErrNotFound
	}
	if s.State != u.From {
		return ErrConflict
	}
	s.State, s.Key, s.Attempts, s.StartedAt, s.FinishedAt, s.Error = u.To, u.Key, u.Attempts, u.StartedAt, u.FinishedAt, u.Error
	m.jobs[jobID] = j
	return nil
}

// GetArtifact returns a cached step output.
func (m *Memory) GetArtifact(_ context.Context, key string) (Artifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.artifacts[key]
	if !ok {
		return Artifact{}, ErrNotFound
	}
	return a, nil
}

// PutArtifact stores a step output once (first write wins).
func (m *Memory) PutArtifact(_ context.Context, a Artifact) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.artifacts[a.StepKey]; !ok {
		m.artifacts[a.StepKey] = a
	}
	return nil
}

// ArtifactCount is for tests.
func (m *Memory) ArtifactCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.artifacts)
}

func (m *Memory) isCurrent(t Transcript) bool {
	for _, o := range m.transcripts {
		if o.VideoID == t.VideoID && o.Language == t.Language && o.Version > t.Version {
			return false
		}
	}
	return true
}

// SaveTranscript adds a new current version.
func (m *Memory) SaveTranscript(_ context.Context, nt NewTranscript) (Transcript, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.videos[nt.VideoID]; !ok {
		return Transcript{}, ErrNotFound
	}
	version := 1
	for _, t := range m.transcripts {
		if t.VideoID == nt.VideoID && t.Language == nt.Language && t.Version >= version {
			version = t.Version + 1
		}
	}
	t := Transcript{ID: uuid.New(), VideoID: nt.VideoID, Version: version, Language: nt.Language,
		Source: nt.Source, ASRModel: nt.ASRModel, DurationS: nt.DurationS, CreatedAt: m.now(),
		Segments: append([]artifact.Segment(nil), nt.Segments...)}
	m.transcripts = append(m.transcripts, t)
	return t, nil
}

// CurrentTranscript returns the newest version for a language.
func (m *Memory) CurrentTranscript(_ context.Context, videoID uuid.UUID, lang string) (Transcript, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *Transcript
	for i, t := range m.transcripts {
		if t.VideoID == videoID && t.Language == lang && (best == nil || t.Version > best.Version) {
			best = &m.transcripts[i]
		}
	}
	if best == nil {
		return Transcript{}, ErrNotFound
	}
	c := *best
	c.Segments = append([]artifact.Segment(nil), best.Segments...)
	return c, nil
}

// SetTranscriptVTT records the VTT object key.
func (m *Memory) SetTranscriptVTT(_ context.Context, id uuid.UUID, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.transcripts {
		if m.transcripts[i].ID == id {
			m.transcripts[i].VTTKey = &key
			return nil
		}
	}
	return ErrNotFound
}

// ReplaceChunks swaps all chunks of a transcript.
func (m *Memory) ReplaceChunks(_ context.Context, t Transcript, chunks []Chunk) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.chunks[t.ID] = append([]Chunk(nil), chunks...)
	return nil
}

// ListChunks returns the chunks of a transcript.
func (m *Memory) ListChunks(_ context.Context, id uuid.UUID) ([]Chunk, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Chunk(nil), m.chunks[id]...), nil
}

// ReplaceChapters swaps the chapters of a video.
func (m *Memory) ReplaceChapters(_ context.Context, id uuid.UUID, set ChapterSet) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.chapters[id] = set
	return nil
}

// GetChapters returns ErrNotFound when there are none.
func (m *Memory) GetChapters(_ context.Context, id uuid.UUID) (ChapterSet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.chapters[id]
	if !ok || len(s.Chapters) == 0 {
		return ChapterSet{}, ErrNotFound
	}
	return s, nil
}

// ReplaceQuiz swaps the quiz of a video.
func (m *Memory) ReplaceQuiz(_ context.Context, id uuid.UUID, set QuizSet) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.quizzes[id] = set
	return nil
}

// GetQuiz returns ErrNotFound when there is none.
func (m *Memory) GetQuiz(_ context.Context, id uuid.UUID) (QuizSet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.quizzes[id]
	if !ok || len(s.Questions) == 0 {
		return QuizSet{}, ErrNotFound
	}
	return s, nil
}

func (m *Memory) visible(t Transcript, f SearchFilter) bool {
	if !m.isCurrent(t) {
		return false
	}
	if f.VideoID != nil && t.VideoID != *f.VideoID {
		return false
	}
	if f.Lang != nil && t.Language != *f.Lang {
		return false
	}
	v := m.videos[t.VideoID]
	return f.IncludePrivate || v.Visibility == "public" || (v.Visibility == "unlisted" && f.VideoID != nil)
}

// tokenScore is the share of query tokens found in text (a stand-in for FTS rank).
func tokenScore(query, text string) float64 {
	q := strings.Fields(query)
	if len(q) == 0 {
		return 0
	}
	words := map[string]bool{}
	for _, w := range strings.Fields(text) {
		words[w] = true
	}
	n := 0
	for _, w := range q {
		if words[w] {
			n++
		}
	}
	return float64(n) / float64(len(q))
}

// SearchSegmentsText matches query tokens in segment text_norm.
func (m *Memory) SearchSegmentsText(_ context.Context, f SearchFilter) ([]Hit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var hits []Hit
	for _, t := range m.transcripts {
		if !m.visible(t, f) {
			continue
		}
		for _, s := range t.Segments {
			if sc := tokenScore(f.Query, s.TextNorm); sc > 0 {
				hits = append(hits, Hit{VideoID: t.VideoID, SegmentIdx: s.Idx, ChunkIdx: -1, StartS: s.StartS, EndS: s.EndS, Text: s.Text, Score: sc})
			}
		}
	}
	return topHits(hits, f.Limit), nil
}

// SearchChunksText matches query tokens in chunk text_norm.
func (m *Memory) SearchChunksText(_ context.Context, f SearchFilter) ([]Hit, error) {
	return m.searchChunks(f, func(c Chunk) (float64, bool) {
		sc := tokenScore(f.Query, c.TextNorm)
		return sc, sc > 0
	})
}

// SearchChunksVector ranks chunks by cosine similarity.
func (m *Memory) SearchChunksVector(_ context.Context, f SearchFilter, vec []float32, model string) ([]Hit, error) {
	// Score is the cosine similarity (= 1 - cosine distance), like the Postgres store.
	return m.searchChunks(f, func(c Chunk) (float64, bool) {
		if c.EmbedModel != model || len(c.Embedding) == 0 {
			return 0, false
		}
		return embed.Dot(vec, c.Embedding), true
	})
}

func (m *Memory) searchChunks(f SearchFilter, score func(Chunk) (float64, bool)) ([]Hit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var hits []Hit
	for _, t := range m.transcripts {
		if !m.visible(t, f) {
			continue
		}
		for _, c := range m.chunks[t.ID] {
			if sc, ok := score(c); ok {
				hits = append(hits, Hit{VideoID: t.VideoID, SegmentIdx: c.SegStart, ChunkIdx: c.Idx, StartS: c.StartS, EndS: c.EndS, Text: c.Text, Score: sc})
			}
		}
	}
	return topHits(hits, f.Limit), nil
}

func topHits(h []Hit, limit int) []Hit {
	sort.SliceStable(h, func(i, j int) bool {
		if h[i].Score != h[j].Score {
			return h[i].Score > h[j].Score
		}
		return h[i].StartS < h[j].StartS
	})
	if limit > 0 && len(h) > limit {
		h = h[:limit]
	}
	return h
}

// LogQA keeps the answer in QA.
func (m *Memory) LogQA(_ context.Context, q QALog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.QA = append(m.QA, q)
	return nil
}

func cloneJob(j Job) Job {
	j.Steps = append([]Step(nil), j.Steps...)
	return j
}
