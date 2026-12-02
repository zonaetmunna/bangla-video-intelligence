package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// videoJSON is the Video schema.
type videoJSON struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Licence       string    `json:"licence"`
	Attribution   *string   `json:"attribution"`
	DurationS     *float64  `json:"duration_s"`
	Language      string    `json:"language"`
	Status        string    `json:"status"`
	Visibility    string    `json:"visibility"`
	ManifestURL   *string   `json:"manifest_url"`
	SubtitleLangs []string  `json:"subtitle_langs"`
	LatestJobID   *string   `json:"latest_job_id"`
	CreatedAt     time.Time `json:"created_at"`
}

func (s *server) videoJSON(r *http.Request, v store.Video) (videoJSON, error) {
	out := videoJSON{ID: v.ID.String(), Title: v.Title, Licence: v.Licence, Attribution: v.Attribution,
		DurationS: v.DurationS, Language: v.Language, Status: v.Status, Visibility: v.Visibility,
		CreatedAt: v.CreatedAt.UTC(), SubtitleLangs: []string{}}
	if v.ManifestKey != nil && s.Store != nil {
		if u := s.Store.PublicURL(*v.ManifestKey); u != "" {
			out.ManifestURL = &u
		}
	}
	langs, err := s.Repo.SubtitleLangs(r.Context(), v.ID)
	if err != nil {
		return out, err
	}
	out.SubtitleLangs = langs
	if id, err := s.Repo.LatestJobID(r.Context(), v.ID); err != nil {
		return out, err
	} else if id != nil {
		str := id.String()
		out.LatestJobID = &str
	}
	return out, nil
}

type videoCreate struct {
	Title       string  `json:"title"`
	Licence     string  `json:"licence"`
	Attribution *string `json:"attribution"`
	SourceURL   *string `json:"source_url"`
	Visibility  string  `json:"visibility"`
}

type videoCreated struct {
	Video           videoJSON  `json:"video"`
	UploadURL       *string    `json:"upload_url"`
	UploadExpiresAt *time.Time `json:"upload_expires_at"`
}

// licenceAllowed rejects NoDerivatives and NonCommercial licences (DESIGN.md section 8.3).
func licenceAllowed(l string) bool {
	up := strings.ToUpper(l)
	for _, part := range strings.FieldsFunc(up, func(r rune) bool { return r == '-' || r == '_' || r == ' ' }) {
		if part == "ND" || part == "NC" {
			return false
		}
	}
	return strings.TrimSpace(l) != ""
}

func (s *server) createVideo(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		problem(w, r, http.StatusBadRequest, "invalid_input", "Idempotency-Key header (8 to 128 characters) is required")
		return
	}
	var in videoCreate
	if !decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	switch {
	case in.Title == "" || len([]rune(in.Title)) > 300:
		problem(w, r, http.StatusBadRequest, "invalid_input", "title must be 1 to 300 characters")
		return
	case !licenceAllowed(in.Licence):
		problem(w, r, http.StatusBadRequest, "invalid_input", "licence is required; ND and NC licences are not allowed")
		return
	}
	if in.Visibility == "" {
		in.Visibility = "private"
	}
	if in.Visibility != "private" && in.Visibility != "unlisted" && in.Visibility != "public" {
		problem(w, r, http.StatusBadRequest, "invalid_input", "visibility must be private, unlisted or public")
		return
	}
	if in.SourceURL != nil && *in.SourceURL != "" {
		u, err := url.Parse(*in.SourceURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !hostInList(u.Hostname(), s.AllowedHosts) {
			problem(w, r, http.StatusBadRequest, "invalid_input", "source_url must be http(s) on an allow-listed host")
			return
		}
	} else {
		in.SourceURL = nil
	}

	ctx := r.Context()
	status := http.StatusCreated
	v, err := s.Repo.GetVideoByIdempotencyKey(ctx, key)
	switch {
	case err == nil:
		status = http.StatusOK
	case errors.Is(err, store.ErrNotFound):
		v, err = s.Repo.CreateVideo(ctx, store.NewVideo{Title: in.Title, SourceURL: in.SourceURL, Licence: in.Licence,
			Attribution: in.Attribution, Visibility: in.Visibility, IdempotencyKey: &key})
		if errors.Is(err, store.ErrConflict) { // a parallel request with the same key won
			v, err = s.Repo.GetVideoByIdempotencyKey(ctx, key)
			status = http.StatusOK
		}
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := videoCreated{}
	if out.Video, err = s.videoJSON(r, v); err != nil {
		s.internal(w, r, err)
		return
	}
	if v.SourceURL == nil && v.Status == store.VideoNew && s.Store != nil {
		u, err := s.Store.PresignPut(ctx, storage.UploadKey(v.ID.String()), s.UploadTTL)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		exp := time.Now().Add(s.UploadTTL).UTC()
		out.UploadURL, out.UploadExpiresAt = &u, &exp
	}
	writeJSON(w, status, out)
}

func hostInList(host string, list []string) bool {
	host = strings.ToLower(host)
	for _, h := range list {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" && (host == h || strings.HasSuffix(host, "."+h)) {
			return true
		}
	}
	return false
}

func (s *server) listVideos(w http.ResponseWriter, r *http.Request) {
	limit, ok := intParam(w, r, "limit", 20, 1, 100)
	if !ok {
		return
	}
	before := time.Now().Add(time.Hour)
	if c := r.URL.Query().Get("cursor"); c != "" {
		raw, err := base64.RawURLEncoding.DecodeString(c)
		n, err2 := strconv.ParseInt(string(raw), 10, 64)
		if err != nil || err2 != nil {
			problem(w, r, http.StatusBadRequest, "invalid_input", "bad cursor")
			return
		}
		before = time.Unix(0, n)
	}
	videos, err := s.Repo.ListVideos(r.Context(), before, limit+1, s.isAdmin(r))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	var next *string
	if len(videos) > limit {
		videos = videos[:limit]
		c := base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(videos[limit-1].CreatedAt.UnixNano(), 10)))
		next = &c
	}
	items := make([]videoJSON, 0, len(videos))
	for _, v := range videos {
		vj, err := s.videoJSON(r, v)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		items = append(items, vj)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

// loadVideo reads {id}. Private videos are only visible with the admin token.
func (s *server) loadVideo(w http.ResponseWriter, r *http.Request) (store.Video, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, r, http.StatusNotFound, "not_found", "video not found")
		return store.Video{}, false
	}
	v, err := s.Repo.GetVideo(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && v.Visibility == "private" && !s.isAdmin(r)) {
		problem(w, r, http.StatusNotFound, "not_found", "video not found")
		return store.Video{}, false
	}
	if err != nil {
		s.internal(w, r, err)
		return store.Video{}, false
	}
	return v, true
}

func (s *server) getVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadVideo(w, r)
	if !ok {
		return
	}
	out, err := s.videoJSON(r, v)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type processRequest struct {
	Pipeline  string `json:"pipeline"`
	ASRModel  string `json:"asr_model"`
	Translate *bool  `json:"translate"`
	Chapters  *bool  `json:"chapters"`
}

func (s *server) processVideo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadVideo(w, r)
	if !ok {
		return
	}
	in := processRequest{}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	if in.Pipeline == "" {
		in.Pipeline = pipeline.PipelineFull
	}
	if in.ASRModel == "" {
		in.ASRModel = "fake"
	}
	if in.Pipeline != pipeline.PipelineFull && in.Pipeline != pipeline.PipelineReASR && in.Pipeline != pipeline.PipelineReEmbed {
		problem(w, r, http.StatusBadRequest, "invalid_input", "pipeline must be full, reasr or reembed")
		return
	}
	if in.Pipeline != pipeline.PipelineFull && v.SourceSHA256 == nil {
		problem(w, r, http.StatusConflict, "conflict", "run the full pipeline first")
		return
	}
	cfg := store.JobConfig{ASRModel: in.ASRModel, EmbedModel: s.EmbedModel, Translate: boolOr(in.Translate, true),
		Chapters: boolOr(in.Chapters, true)}
	cfg.Quiz = cfg.Chapters
	ctx := r.Context()
	if active, err := s.Repo.ActiveJob(ctx, v.ID); err != nil {
		s.internal(w, r, err)
		return
	} else if active != nil {
		problem(w, r, http.StatusConflict, "conflict", "a job is already running for this video: "+active.ID.String())
		return
	}
	steps := pipeline.Steps(in.Pipeline, cfg)
	job, err := s.Repo.CreateJob(ctx, v.ID, in.Pipeline, cfg, steps)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if err := s.Queue.Enqueue(ctx, job.ID, steps[0]); err != nil {
		msg := "queue unavailable: " + err.Error()
		now := time.Now()
		_ = s.Repo.SetJobState(ctx, job.ID, job.State, "failed", &msg, &now)
		problem(w, r, http.StatusServiceUnavailable, "queue_unavailable", "could not queue the job; is Redis running?")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID.String(), "est_cost_usd": 0})
}

func boolOr(b *bool, d bool) bool {
	if b == nil {
		return d
	}
	return *b
}

// decode reads a JSON body (max 1 MB).
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		problem(w, r, http.StatusBadRequest, "invalid_input", "bad JSON body: "+err.Error())
		return false
	}
	return true
}

func intParam(w http.ResponseWriter, r *http.Request, name string, def, lo, hi int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < lo || n > hi {
		problem(w, r, http.StatusBadRequest, "invalid_input", name+" must be a number from "+itoa(lo)+" to "+itoa(hi))
		return 0, false
	}
	return n, true
}

func itoa(n int) string { return strconv.Itoa(n) }

func (s *server) internal(w http.ResponseWriter, r *http.Request, err error) {
	s.Logger.Error("request failed", "path", r.URL.Path, "err", err)
	problem(w, r, http.StatusInternalServerError, "internal", "internal error")
}
