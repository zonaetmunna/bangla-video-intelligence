package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/chunk"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/inference"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

func stepKeyOf(sc *stepCtx, step string) string {
	if s := sc.job.Step(step); s != nil {
		return s.Key
	}
	return ""
}

func durationOf(v store.Video) float64 {
	if v.DurationS != nil {
		return *v.DurationS
	}
	return 0
}

// --- vad ---------------------------------------------------------------------------------

type vadOutput struct {
	Regions  []artifact.TimeSpan `json:"regions"`
	Fallback bool                `json:"fallback"`
}

func (r *Runner) keyVAD(ctx context.Context, sc *stepCtx) (string, error) {
	a, err := r.audio(ctx, sc)
	if err != nil {
		return "", err
	}
	return hashKey(a.AudioKey, VAD, "silero-default"), nil
}

func (r *Runner) runVAD(ctx context.Context, sc *stepCtx, key string) error {
	sha, err := sourceSHA(sc)
	if err != nil {
		return err
	}
	a, err := r.audio(ctx, sc)
	if err != nil {
		return err
	}
	out := vadOutput{Fallback: true}
	if r.Inference != nil {
		u, err := r.Store.PresignGet(ctx, a.AudioKey, time3h)
		if err != nil {
			return err
		}
		if parsed, _ := url.Parse(u); parsed != nil && parsed.Scheme != "file" {
			regions, err := r.Inference.VAD(ctx, u)
			var ie *inference.Error
			switch {
			case err == nil:
				out = vadOutput{Regions: regions}
			case errors.Is(err, inference.ErrNotImplemented):
				r.Logger.Info("VAD not available (501): using fixed 30 s windows")
			case errors.As(err, &ie) && !ie.Retryable():
				r.Logger.Warn("VAD failed: using fixed 30 s windows", "err", err)
			default:
				return err // service down: retry later
			}
		}
	}
	return r.putJSON(ctx, storage.VADKey(sha), key, out, nil)
}

// --- chunk -------------------------------------------------------------------------------

type chunkOutput struct {
	Windows   []artifact.TimeSpan `json:"windows"`
	DurationS float64             `json:"duration_s"`
}

func (r *Runner) keyChunk(_ context.Context, sc *stepCtx) (string, error) {
	return hashKey(stepKeyOf(sc, VAD), Chunk, "15-30s-pad0.2", strconv.FormatFloat(durationOf(sc.video), 'f', 3, 64)), nil
}

func (r *Runner) runChunk(ctx context.Context, sc *stepCtx, key string) error {
	sha, err := sourceSHA(sc)
	if err != nil {
		return err
	}
	var regions []artifact.TimeSpan
	if a, err := r.input(ctx, sc, VAD); err == nil {
		var v vadOutput
		if err := r.readJSON(ctx, a.ObjectKey, &v); err != nil {
			return err
		}
		regions = v.Regions
	}
	d := durationOf(sc.video)
	return r.putJSON(ctx, storage.ChunksKey(sha), key, chunkOutput{Windows: chunk.AudioWindows(regions, d), DurationS: d}, nil)
}

// --- asr ---------------------------------------------------------------------------------

func (r *Runner) asrModel(sc *stepCtx) string {
	if m := sc.job.Config.ASRModel; m != "" {
		return m
	}
	return "fake"
}

func (r *Runner) keyASR(ctx context.Context, sc *stepCtx) (string, error) {
	a, err := r.audio(ctx, sc)
	if err != nil {
		return "", err
	}
	if r.FFmpeg == nil {
		// Without ffmpeg the whole file goes to ASR in one call, so the windows do not matter.
		return hashKey(a.AudioKey, "whole-file", ASR, r.asrModel(sc)), nil
	}
	return hashKey(a.AudioKey, stepKeyOf(sc, Chunk), ASR, r.asrModel(sc)), nil
}

func (r *Runner) runASR(ctx context.Context, sc *stepCtx, key string) error {
	if r.Inference == nil {
		return errors.New("no inference service configured")
	}
	sha, err := sourceSHA(sc)
	if err != nil {
		return err
	}
	a, err := r.audio(ctx, sc)
	if err != nil {
		return err
	}
	var windows []artifact.TimeSpan
	if c, err := r.input(ctx, sc, Chunk); err == nil {
		var co chunkOutput
		if err := r.readJSON(ctx, c.ObjectKey, &co); err != nil {
			return err
		}
		windows = co.Windows
	}
	dir, err := r.tempDir(sc)
	if err != nil {
		return err
	}
	audioPath := filepath.Join(dir, "audio"+path.Ext(a.AudioKey))
	if err := getFile(ctx, r.Store, a.AudioKey, audioPath); err != nil {
		return err
	}
	model := r.asrModel(sc)
	opt := inference.ASROptions{Model: model, Language: "bn", WordTimestamps: true}

	var result inference.ASRResult
	if r.FFmpeg != nil && len(windows) > 1 {
		for i, w := range windows {
			part := filepath.Join(dir, fmt.Sprintf("part-%04d.flac", i))
			if err := r.FFmpeg.Cut(ctx, audioPath, part, w.StartS, w.EndS); err != nil {
				return err
			}
			opt.OffsetS = w.StartS
			res, err := r.transcribeFile(ctx, part, opt)
			if err != nil {
				return fmt.Errorf("window %d: %w", i, err)
			}
			result.Model, result.ModelRevision, result.Language = res.Model, res.ModelRevision, res.Language
			result.ProcessingS += res.ProcessingS
			result.Segments = append(result.Segments, res.Segments...)
			result.DurationS = max(result.DurationS, w.EndS)
		}
	} else {
		if result, err = r.transcribeFile(ctx, audioPath, opt); err != nil {
			return err
		}
	}
	sort.SliceStable(result.Segments, func(i, j int) bool { return result.Segments[i].StartS < result.Segments[j].StartS })
	for i := range result.Segments {
		result.Segments[i].Idx = i
	}
	if sc.video.DurationS == nil && result.DurationS > 0 {
		d := result.DurationS
		if err := r.Repo.SetVideoSource(ctx, sc.video.ID, sha, sc.video.SourceKey, &d); err != nil {
			return err
		}
		sc.video.DurationS = &d
	}
	return r.putJSON(ctx, storage.ASRKey(sha, model), key, result, nil)
}

func (r *Runner) transcribeFile(ctx context.Context, p string, opt inference.ASROptions) (inference.ASRResult, error) {
	f, err := os.Open(p)
	if err != nil {
		return inference.ASRResult{}, err
	}
	defer f.Close()
	return r.Inference.Transcribe(ctx, f, filepath.Base(p), opt)
}

// --- normalise ---------------------------------------------------------------------------

type textOutput struct {
	Model     string             `json:"model"`
	Revision  *string            `json:"model_revision"`
	DurationS float64            `json:"duration_s"`
	Segments  []artifact.Segment `json:"segments"`
}

func (r *Runner) keyNormalise(_ context.Context, sc *stepCtx) (string, error) {
	return hashKey(stepKeyOf(sc, ASR), Normalise, "display+strict"), nil
}

func (r *Runner) runNormalise(ctx context.Context, sc *stepCtx, key string) error {
	a, err := r.input(ctx, sc, ASR)
	if err != nil {
		return err
	}
	var res inference.ASRResult
	if err := r.readJSON(ctx, a.ObjectKey, &res); err != nil {
		return err
	}
	out := textOutput{Model: res.Model, Revision: res.ModelRevision, DurationS: max(res.DurationS, durationOf(sc.video))}
	for _, s := range res.Segments {
		s.Text = normalize.Display(s.Text)
		if s.Text == "" {
			continue
		}
		s.TextNorm = normalize.Strict(s.Text)
		s.Lang = normalize.Lang(s.Text)
		out.Segments = append(out.Segments, s)
	}
	return r.putJSON(ctx, storage.StepKey(Normalise, key), key, out, nil)
}

// --- align -------------------------------------------------------------------------------

func (r *Runner) keyAlign(_ context.Context, sc *stepCtx) (string, error) {
	return hashKey(stepKeyOf(sc, Normalise), Align, "resegment-1-7s-2x42"), nil
}

type alignMeta struct {
	TranscriptVersion int `json:"transcript_version"`
}

func (r *Runner) runAlign(ctx context.Context, sc *stepCtx, key string) error {
	a, err := r.input(ctx, sc, Normalise)
	if err != nil {
		return err
	}
	var in textOutput
	if err := r.readJSON(ctx, a.ObjectKey, &in); err != nil {
		return err
	}
	segs := vtt.Resegment(in.Segments, in.DurationS)
	for i := range segs {
		segs[i].TextNorm = normalize.Strict(segs[i].Text)
	}
	if err := artifact.ValidateSegments(segs); err != nil {
		return fmt.Errorf("align: %w", err)
	}
	out := textOutput{Model: in.Model, Revision: in.Revision, DurationS: in.DurationS, Segments: segs}
	t, err := r.saveASRTranscript(ctx, sc, out)
	if err != nil {
		return err
	}
	return r.putJSON(ctx, storage.StepKey(Align, key), key, out, alignMeta{TranscriptVersion: t.Version})
}

func (r *Runner) saveASRTranscript(ctx context.Context, sc *stepCtx, out textOutput) (store.Transcript, error) {
	model := out.Model
	if model == "" {
		model = r.asrModel(sc)
	}
	if out.Revision != nil && *out.Revision != "" {
		model += "@" + *out.Revision
	}
	return r.Repo.SaveTranscript(ctx, store.NewTranscript{VideoID: sc.video.ID, Language: "bn", Source: "asr",
		ASRModel: &model, DurationS: out.DurationS, Segments: out.Segments})
}

// restoreAlign makes the cached segments the current transcript (only if they are not already).
func (r *Runner) restoreAlign(ctx context.Context, sc *stepCtx, a store.Artifact) error {
	var out textOutput
	if err := r.readJSON(ctx, a.ObjectKey, &out); err != nil {
		return err
	}
	if cur, err := r.current(ctx, sc, "bn"); err == nil && digest(cur.Segments) == digest(out.Segments) {
		return nil
	}
	_, err := r.saveASRTranscript(ctx, sc, out)
	return err
}

// --- webvtt ------------------------------------------------------------------------------

// time3h is how long presigned URLs for other services live.
const time3h = 3 * time.Hour

// current returns the current transcript of the step's video in lang.
func (r *Runner) current(ctx context.Context, sc *stepCtx, lang string) (store.Transcript, error) {
	return r.Repo.CurrentTranscript(ctx, sc.video.ID, lang)
}

func (r *Runner) keyWebVTT(ctx context.Context, sc *stepCtx) (string, error) {
	cur, err := r.Repo.CurrentTranscript(ctx, sc.video.ID, "bn")
	if err != nil {
		return "", fmt.Errorf("webvtt: %w", err)
	}
	return hashKey(digest(cur.Segments), WebVTT, "bn", "hls-map"), nil
}

func (r *Runner) runWebVTT(ctx context.Context, sc *stepCtx, key string) error {
	cur, err := r.Repo.CurrentTranscript(ctx, sc.video.ID, "bn")
	if err != nil {
		return err
	}
	objKey, size, err := r.writeVTT(ctx, sc.video.ID.String(), cur, true)
	if err != nil {
		return err
	}
	if err := r.Repo.SetTranscriptVTT(ctx, cur.ID, objKey); err != nil {
		return err
	}
	return r.putArtifact(ctx, key, objKey, size, nil)
}

// writeVTT stores the WebVTT file of a transcript and returns its key.
// TODO(week 3): read MPEGTS from the first HLS segment instead of 0 (CONTRACTS.md section 5).
func (r *Runner) writeVTT(ctx context.Context, videoID string, t store.Transcript, hlsMap bool) (string, int64, error) {
	text, err := vtt.Build(t.Segments, vtt.Options{TimestampMap: hlsMap, MPEGTS: 0})
	if err != nil {
		return "", 0, Permanent(fmt.Errorf("webvtt: %w", err))
	}
	key := storage.VTTKey(videoID, t.Language, t.Version)
	if err := storage.PutBytes(ctx, r.Store, key, []byte(text), "text/vtt"); err != nil {
		return "", 0, err
	}
	return key, int64(len(text)), nil
}

func (r *Runner) restoreWebVTT(ctx context.Context, sc *stepCtx, a store.Artifact) error {
	cur, err := r.Repo.CurrentTranscript(ctx, sc.video.ID, "bn")
	if err != nil {
		return err
	}
	if cur.VTTKey != nil {
		return nil
	}
	return r.Repo.SetTranscriptVTT(ctx, cur.ID, a.ObjectKey)
}

// digest is a content hash of segment times and text.
func digest(segs []artifact.Segment) string {
	type s struct {
		I int     `json:"i"`
		A float64 `json:"a"`
		B float64 `json:"b"`
		T string  `json:"t"`
	}
	list := make([]s, len(segs))
	for i, x := range segs {
		list[i] = s{I: x.Idx, A: x.StartS, B: x.EndS, T: x.Text}
	}
	b, _ := json.Marshal(list)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
