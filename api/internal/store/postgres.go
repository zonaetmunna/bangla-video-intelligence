package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/db/sqlc"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
)

// VectorDim is the size of transcript_chunks.embedding (BGE-M3). Smaller vectors are zero-padded.
const VectorDim = 1024

// Postgres is the production Repo.
type Postgres struct {
	pool *pgxpool.Pool
	q    *sqlc.Queries
}

// NewPostgres wraps a pool.
func NewPostgres(pool *pgxpool.Pool) *Postgres {
	return &Postgres{pool: pool, q: sqlc.New(pool)}
}

// Ping checks the connection.
func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func toVideo(v sqlc.Video) Video {
	return Video{ID: v.ID, Title: v.Title, SourceSHA256: v.SourceSha256, SourceKey: v.SourceKey,
		SourceURL: v.SourceUrl, Licence: v.Licence, Attribution: v.Attribution, DurationS: v.DurationS,
		Language: v.Language, ManifestKey: v.ManifestKey, Status: v.Status, Visibility: v.Visibility,
		IdempotencyKey: v.IdempotencyKey, CreatedAt: v.CreatedAt}
}

// CreateVideo inserts a video. A repeated idempotency key returns ErrConflict.
func (p *Postgres) CreateVideo(ctx context.Context, v NewVideo) (Video, error) {
	vis := v.Visibility
	if vis == "" {
		vis = "private"
	}
	row, err := p.q.CreateVideo(ctx, sqlc.CreateVideoParams{Title: v.Title, SourceKey: v.SourceKey,
		SourceUrl: v.SourceURL, Licence: v.Licence, Attribution: v.Attribution, Visibility: vis,
		IdempotencyKey: v.IdempotencyKey})
	if isUniqueViolation(err) {
		return Video{}, ErrConflict
	}
	if err != nil {
		return Video{}, err
	}
	return toVideo(row), nil
}

// GetVideo returns one video.
func (p *Postgres) GetVideo(ctx context.Context, id uuid.UUID) (Video, error) {
	row, err := p.q.GetVideo(ctx, id)
	if err != nil {
		return Video{}, notFound(err)
	}
	return toVideo(row), nil
}

// GetVideoByIdempotencyKey finds a video by its creation key.
func (p *Postgres) GetVideoByIdempotencyKey(ctx context.Context, key string) (Video, error) {
	row, err := p.q.GetVideoByIdempotencyKey(ctx, &key)
	if err != nil {
		return Video{}, notFound(err)
	}
	return toVideo(row), nil
}

// ListVideos pages by created_at.
func (p *Postgres) ListVideos(ctx context.Context, before time.Time, limit int, includeAll bool) ([]Video, error) {
	rows, err := p.q.ListVideos(ctx, sqlc.ListVideosParams{Before: before, IncludeAll: includeAll, Lim: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Video, len(rows))
	for i, r := range rows {
		out[i] = toVideo(r)
	}
	return out, nil
}

// SetVideoSource records the checked upload.
func (p *Postgres) SetVideoSource(ctx context.Context, id uuid.UUID, sha, key string, d *float64) error {
	err := p.q.SetVideoSource(ctx, sqlc.SetVideoSourceParams{ID: id, SourceSha256: &sha, SourceKey: key, DurationS: d})
	if isUniqueViolation(err) {
		return ErrConflict // videos.source_sha256 is unique: the same file is another video
	}
	return err
}

// SetVideoStatus sets videos.status.
func (p *Postgres) SetVideoStatus(ctx context.Context, id uuid.UUID, status string) error {
	return p.q.SetVideoStatus(ctx, sqlc.SetVideoStatusParams{ID: id, Status: status})
}

// SetVideoManifest flips the manifest pointer.
func (p *Postgres) SetVideoManifest(ctx context.Context, id uuid.UUID, key string) error {
	return p.q.SetVideoManifest(ctx, sqlc.SetVideoManifestParams{ID: id, ManifestKey: &key})
}

// SubtitleLangs lists languages with a current VTT.
func (p *Postgres) SubtitleLangs(ctx context.Context, id uuid.UUID) ([]string, error) {
	return p.q.SubtitleLangs(ctx, id)
}

// LatestJobID returns the newest job of a video, or nil.
func (p *Postgres) LatestJobID(ctx context.Context, videoID uuid.UUID) (*uuid.UUID, error) {
	id, err := p.q.LatestJobID(ctx, videoID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// CreateJob inserts a job and its steps in one transaction.
func (p *Postgres) CreateJob(ctx context.Context, videoID uuid.UUID, pipeline string, cfg JobConfig, steps []string) (Job, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return Job{}, err
	}
	var id uuid.UUID
	err = pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		j, err := q.CreateJob(ctx, sqlc.CreateJobParams{VideoID: videoID, Pipeline: pipeline, Config: raw})
		if err != nil {
			return err
		}
		id = j.ID
		for i, s := range steps {
			if err := q.CreateJobStep(ctx, sqlc.CreateJobStepParams{JobID: j.ID, Step: s, Seq: int32(i)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Job{}, fmt.Errorf("create job: %w", err)
	}
	return p.GetJob(ctx, id)
}

func (p *Postgres) loadJob(ctx context.Context, j sqlc.Job) (Job, error) {
	var cfg JobConfig
	if len(j.Config) > 0 {
		if err := json.Unmarshal(j.Config, &cfg); err != nil {
			return Job{}, fmt.Errorf("job config: %w", err)
		}
	}
	rows, err := p.q.ListJobSteps(ctx, j.ID)
	if err != nil {
		return Job{}, err
	}
	out := Job{ID: j.ID, VideoID: j.VideoID, Pipeline: j.Pipeline, Config: cfg, State: jobstate.JobState(j.State),
		Error: j.Error, CreatedAt: j.CreatedAt, FinishedAt: j.FinishedAt}
	for _, s := range rows {
		out.Steps = append(out.Steps, Step{Name: s.Step, Seq: int(s.Seq), Key: s.StepKey,
			State: jobstate.StepState(s.State), Attempts: int(s.Attempts), StartedAt: s.StartedAt,
			FinishedAt: s.FinishedAt, Error: s.Error})
	}
	return out, nil
}

// GetJob returns a job with steps.
func (p *Postgres) GetJob(ctx context.Context, id uuid.UUID) (Job, error) {
	j, err := p.q.GetJob(ctx, id)
	if err != nil {
		return Job{}, notFound(err)
	}
	return p.loadJob(ctx, j)
}

// ActiveJob returns the queued or running job of a video, or nil.
func (p *Postgres) ActiveJob(ctx context.Context, videoID uuid.UUID) (*Job, error) {
	j, err := p.q.ActiveJobForVideo(ctx, videoID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := p.loadJob(ctx, j)
	return &out, err
}

// SetJobState is compare-and-set on the job state.
func (p *Postgres) SetJobState(ctx context.Context, id uuid.UUID, from, to jobstate.JobState, errMsg *string, fin *time.Time) error {
	n, err := p.q.SetJobState(ctx, sqlc.SetJobStateParams{ID: id, FromState: string(from), ToState: string(to),
		Error: errMsg, FinishedAt: fin})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

// SetStep is compare-and-set on a step.
func (p *Postgres) SetStep(ctx context.Context, jobID uuid.UUID, step string, u StepUpdate) error {
	n, err := p.q.SetJobStep(ctx, sqlc.SetJobStepParams{JobID: jobID, Step: step, FromState: string(u.From),
		ToState: string(u.To), StepKey: u.Key, Attempts: int32(u.Attempts), StartedAt: u.StartedAt,
		FinishedAt: u.FinishedAt, Error: u.Error})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

// GetArtifact returns a cached step output.
func (p *Postgres) GetArtifact(ctx context.Context, key string) (Artifact, error) {
	a, err := p.q.GetArtifact(ctx, key)
	if err != nil {
		return Artifact{}, notFound(err)
	}
	var size int64
	if a.Bytes != nil {
		size = *a.Bytes
	}
	return Artifact{StepKey: a.StepKey, ObjectKey: a.ObjectKey, Bytes: size, Meta: a.Meta}, nil
}

// PutArtifact stores a step output (first write wins).
func (p *Postgres) PutArtifact(ctx context.Context, a Artifact) error {
	size := a.Bytes
	return p.q.PutArtifact(ctx, sqlc.PutArtifactParams{StepKey: a.StepKey, ObjectKey: a.ObjectKey, Bytes: &size, Meta: a.Meta})
}

// SaveTranscript writes a new current version and its segments in one transaction,
// so a half-written transcript is never visible.
func (p *Postgres) SaveTranscript(ctx context.Context, nt NewTranscript) (Transcript, error) {
	var out Transcript
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		if _, err := q.LockVideo(ctx, nt.VideoID); err != nil {
			return notFound(err)
		}
		version, err := q.NextTranscriptVersion(ctx, sqlc.NextTranscriptVersionParams{VideoID: nt.VideoID, Language: nt.Language})
		if err != nil {
			return err
		}
		if err := q.ClearCurrentTranscript(ctx, sqlc.ClearCurrentTranscriptParams{VideoID: nt.VideoID, Language: nt.Language}); err != nil {
			return err
		}
		t, err := q.InsertTranscript(ctx, sqlc.InsertTranscriptParams{VideoID: nt.VideoID, Version: version,
			Language: nt.Language, AsrModel: nt.ASRModel, Source: nt.Source, DurationS: nt.DurationS})
		if err != nil {
			return err
		}
		for _, s := range nt.Segments {
			var words []byte
			if len(s.Words) > 0 {
				if words, err = json.Marshal(s.Words); err != nil {
					return err
				}
			}
			if err := q.InsertSegment(ctx, sqlc.InsertSegmentParams{TranscriptID: t.ID, Idx: int32(s.Idx),
				StartS: s.StartS, EndS: s.EndS, Text: s.Text, TextNorm: s.TextNorm, Lang: s.Lang,
				Confidence: f32(s.Confidence), Words: words, AvgLogprob: f32(s.AvgLogprob)}); err != nil {
				return fmt.Errorf("segment %d: %w", s.Idx, err)
			}
		}
		out = toTranscript(t)
		out.Segments = nt.Segments
		return nil
	})
	return out, err
}

func toTranscript(t sqlc.Transcript) Transcript {
	return Transcript{ID: t.ID, VideoID: t.VideoID, Version: int(t.Version), Language: t.Language,
		Source: t.Source, ASRModel: t.AsrModel, VTTKey: t.VttKey, DurationS: t.DurationS, CreatedAt: t.CreatedAt}
}

// CurrentTranscript returns the current version with segments.
func (p *Postgres) CurrentTranscript(ctx context.Context, videoID uuid.UUID, lang string) (Transcript, error) {
	t, err := p.q.CurrentTranscript(ctx, sqlc.CurrentTranscriptParams{VideoID: videoID, Language: lang})
	if err != nil {
		return Transcript{}, notFound(err)
	}
	rows, err := p.q.ListSegments(ctx, t.ID)
	if err != nil {
		return Transcript{}, err
	}
	out := toTranscript(t)
	out.Segments = make([]artifact.Segment, 0, len(rows))
	for _, r := range rows {
		s := artifact.Segment{Idx: int(r.Idx), StartS: r.StartS, EndS: r.EndS, Text: r.Text, TextNorm: r.TextNorm,
			Lang: r.Lang, Confidence: f64(r.Confidence), AvgLogprob: f64(r.AvgLogprob)}
		if len(r.Words) > 0 {
			if err := json.Unmarshal(r.Words, &s.Words); err != nil {
				return Transcript{}, fmt.Errorf("segment %d words: %w", r.Idx, err)
			}
		}
		out.Segments = append(out.Segments, s)
	}
	return out, nil
}

// SetTranscriptVTT records the VTT object key.
func (p *Postgres) SetTranscriptVTT(ctx context.Context, id uuid.UUID, key string) error {
	return p.q.SetTranscriptVTT(ctx, sqlc.SetTranscriptVTTParams{ID: id, VttKey: &key})
}

// ReplaceChunks swaps all chunks of a transcript in one transaction.
func (p *Postgres) ReplaceChunks(ctx context.Context, t Transcript, chunks []Chunk) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		if err := q.DeleteChunks(ctx, t.ID); err != nil {
			return err
		}
		for _, c := range chunks {
			var vec *pgvector.Vector
			if len(c.Embedding) > 0 {
				if len(c.Embedding) > VectorDim {
					return fmt.Errorf("chunk %d: vector has %d dims, the column has %d", c.Idx, len(c.Embedding), VectorDim)
				}
				v := pgvector.NewVector(embed.Pad(c.Embedding, VectorDim))
				vec = &v
			}
			if err := q.InsertChunk(ctx, sqlc.InsertChunkParams{TranscriptID: t.ID, VideoID: t.VideoID,
				ChunkIdx: int32(c.Idx), StartS: c.StartS, EndS: c.EndS, Text: c.Text, TextNorm: c.TextNorm,
				Lang: c.Lang, SegStartIdx: int32(c.SegStart), SegEndIdx: int32(c.SegEnd), Embedding: vec,
				EmbedModel: c.EmbedModel, EmbedDim: int32(len(c.Embedding))}); err != nil {
				return fmt.Errorf("chunk %d: %w", c.Idx, err)
			}
		}
		return nil
	})
}

// ListChunks returns the chunks of a transcript with vectors cut back to their real size.
func (p *Postgres) ListChunks(ctx context.Context, id uuid.UUID) ([]Chunk, error) {
	rows, err := p.q.ListChunks(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]Chunk, len(rows))
	for i, r := range rows {
		c := Chunk{Idx: int(r.ChunkIdx), StartS: r.StartS, EndS: r.EndS, Text: r.Text, TextNorm: r.TextNorm,
			Lang: r.Lang, SegStart: int(r.SegStartIdx), SegEnd: int(r.SegEndIdx), EmbedModel: r.EmbedModel}
		if r.Embedding != nil {
			v := r.Embedding.Slice()
			if int(r.EmbedDim) > 0 && int(r.EmbedDim) <= len(v) {
				v = v[:r.EmbedDim]
			}
			c.Embedding = v
		}
		out[i] = c
	}
	return out, nil
}

// ReplaceChapters swaps the chapters of a video.
func (p *Postgres) ReplaceChapters(ctx context.Context, videoID uuid.UUID, set ChapterSet) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		if err := q.DeleteChapters(ctx, videoID); err != nil {
			return err
		}
		model := set.Model
		for _, c := range set.Chapters {
			if err := q.InsertChapter(ctx, sqlc.InsertChapterParams{VideoID: videoID, TranscriptVersion: int32(set.TranscriptVersion),
				Idx: int32(c.Idx), StartS: c.StartS, EndS: c.EndS, TitleBn: c.TitleBn, TitleEn: c.TitleEn,
				Summary: c.Summary, Model: &model}); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetChapters returns the chapters of a video, or ErrNotFound.
func (p *Postgres) GetChapters(ctx context.Context, videoID uuid.UUID) (ChapterSet, error) {
	rows, err := p.q.ListChapters(ctx, videoID)
	if err != nil {
		return ChapterSet{}, err
	}
	if len(rows) == 0 {
		return ChapterSet{}, ErrNotFound
	}
	set := ChapterSet{TranscriptVersion: int(rows[0].TranscriptVersion)}
	if rows[0].Model != nil {
		set.Model = *rows[0].Model
	}
	for _, r := range rows {
		set.Chapters = append(set.Chapters, artifact.Chapter{Idx: int(r.Idx), StartS: r.StartS, EndS: r.EndS,
			TitleBn: r.TitleBn, TitleEn: r.TitleEn, Summary: r.Summary})
	}
	return set, nil
}

// ReplaceQuiz swaps the quiz of a video.
func (p *Postgres) ReplaceQuiz(ctx context.Context, videoID uuid.UUID, set QuizSet) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		if err := q.DeleteQuiz(ctx, videoID); err != nil {
			return err
		}
		for _, qu := range set.Questions {
			opts, err := json.Marshal(qu.Options)
			if err != nil {
				return err
			}
			var chIdx *int32
			if qu.ChapterIdx != nil {
				v := int32(*qu.ChapterIdx)
				chIdx = &v
			}
			if err := q.InsertQuizQuestion(ctx, sqlc.InsertQuizQuestionParams{VideoID: videoID, Qid: qu.ID,
				ChapterIdx: chIdx, TranscriptVersion: int32(set.TranscriptVersion), Question: qu.Question,
				Lang: qu.Lang, Options: opts, AnswerIdx: int32(qu.AnswerIdx), Explanation: qu.Explanation,
				SourceStartS: qu.Source.StartS, SourceEndS: qu.Source.EndS, Model: set.Model}); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetQuiz returns the quiz of a video, or ErrNotFound.
func (p *Postgres) GetQuiz(ctx context.Context, videoID uuid.UUID) (QuizSet, error) {
	rows, err := p.q.ListQuiz(ctx, videoID)
	if err != nil {
		return QuizSet{}, err
	}
	if len(rows) == 0 {
		return QuizSet{}, ErrNotFound
	}
	set := QuizSet{TranscriptVersion: int(rows[0].TranscriptVersion), Model: rows[0].Model}
	for _, r := range rows {
		q := artifact.Question{ID: r.Qid, Question: r.Question, Lang: r.Lang, AnswerIdx: int(r.AnswerIdx),
			Explanation: r.Explanation, Source: artifact.TimeSpan{StartS: r.SourceStartS, EndS: r.SourceEndS}}
		if r.ChapterIdx != nil {
			v := int(*r.ChapterIdx)
			q.ChapterIdx = &v
		}
		if err := json.Unmarshal(r.Options, &q.Options); err != nil {
			return QuizSet{}, fmt.Errorf("quiz %s options: %w", r.Qid, err)
		}
		set.Questions = append(set.Questions, q)
	}
	return set, nil
}

// SearchSegmentsText runs full-text + trigram search on segments.
func (p *Postgres) SearchSegmentsText(ctx context.Context, f SearchFilter) ([]Hit, error) {
	rows, err := p.q.SearchSegmentsText(ctx, sqlc.SearchSegmentsTextParams{Q: f.Query, VideoID: f.VideoID,
		IncludePrivate: f.IncludePrivate, Lang: f.Lang, Lim: int32(f.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Hit, len(rows))
	for i, r := range rows {
		out[i] = Hit{VideoID: r.VideoID, SegmentIdx: int(r.Idx), ChunkIdx: -1, StartS: r.StartS, EndS: r.EndS, Text: r.Text, Score: r.Score}
	}
	return out, nil
}

// SearchChunksText runs full-text + trigram search on chunks.
func (p *Postgres) SearchChunksText(ctx context.Context, f SearchFilter) ([]Hit, error) {
	rows, err := p.q.SearchChunksText(ctx, sqlc.SearchChunksTextParams{Q: f.Query, VideoID: f.VideoID,
		IncludePrivate: f.IncludePrivate, Lang: f.Lang, Lim: int32(f.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Hit, len(rows))
	for i, r := range rows {
		out[i] = Hit{VideoID: r.VideoID, SegmentIdx: int(r.SegStartIdx), ChunkIdx: int(r.ChunkIdx), StartS: r.StartS, EndS: r.EndS, Text: r.Text, Score: r.Score}
	}
	return out, nil
}

// SearchChunksVector ranks chunks by cosine distance (pgvector HNSW index).
func (p *Postgres) SearchChunksVector(ctx context.Context, f SearchFilter, vec []float32, model string) ([]Hit, error) {
	if len(vec) > VectorDim {
		return nil, fmt.Errorf("query vector has %d dims, max %d", len(vec), VectorDim)
	}
	rows, err := p.q.SearchChunksVector(ctx, sqlc.SearchChunksVectorParams{Embedding: pgvector.NewVector(embed.Pad(vec, VectorDim)),
		EmbedModel: model, VideoID: f.VideoID, IncludePrivate: f.IncludePrivate, Lang: f.Lang, Lim: int32(f.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Hit, len(rows))
	for i, r := range rows {
		out[i] = Hit{VideoID: r.VideoID, SegmentIdx: int(r.SegStartIdx), ChunkIdx: int(r.ChunkIdx), StartS: r.StartS, EndS: r.EndS, Text: r.Text, Score: 1 - r.Distance}
	}
	return out, nil
}

// LogQA stores one "ask" answer.
func (p *Postgres) LogQA(ctx context.Context, q QALog) error {
	lat, in, out := int32(q.LatencyMS), int32(q.TokensIn), int32(q.TokensOut)
	cit := []byte(q.Citations)
	if len(cit) == 0 {
		cit = []byte("[]")
	}
	return p.q.InsertQALog(ctx, sqlc.InsertQALogParams{VideoID: q.VideoID, Question: q.Question, Answer: &q.Answer,
		Citations: cit, NotFound: q.NotFound, Model: &q.Model, LatencyMs: &lat, TokensIn: &in, TokensOut: &out})
}

func f32(v *float64) *float32 {
	if v == nil {
		return nil
	}
	f := float32(*v)
	return &f
}

func f64(v *float32) *float64 {
	if v == nil {
		return nil
	}
	f := float64(*v)
	return &f
}

var (
	_ Repo = (*Postgres)(nil)
	_ Repo = (*Memory)(nil)
)
