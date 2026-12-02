package httpapi

import (
	"errors"
	"net/http"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/pipeline"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/storage"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/vtt"
)

func langParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	lang := r.URL.Query().Get("lang")
	if lang == "" {
		return "bn", true
	}
	if lang != "bn" && lang != "en" {
		problem(w, r, http.StatusBadRequest, "invalid_input", "lang must be bn or en")
		return "", false
	}
	return lang, true
}

func (s *server) transcript(w http.ResponseWriter, r *http.Request) (store.Transcript, bool) {
	v, ok := s.loadVideo(w, r)
	if !ok {
		return store.Transcript{}, false
	}
	lang, ok := langParam(w, r)
	if !ok {
		return store.Transcript{}, false
	}
	t, err := s.Repo.CurrentTranscript(r.Context(), v.ID, lang)
	if errors.Is(err, store.ErrNotFound) {
		problem(w, r, http.StatusNotFound, "not_found", "no "+lang+" transcript yet")
		return t, false
	}
	if err != nil {
		s.internal(w, r, err)
		return t, false
	}
	return t, true
}

func (s *server) getTranscript(w http.ResponseWriter, r *http.Request) {
	t, ok := s.transcript(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, pipeline.TranscriptArtifact(t.VideoID.String(), t))
}

func (s *server) getSubtitles(w http.ResponseWriter, r *http.Request) {
	t, ok := s.transcript(w, r)
	if !ok {
		return
	}
	var body []byte
	if t.VTTKey != nil && s.Store != nil {
		data, err := storage.GetBytes(r.Context(), s.Store, *t.VTTKey)
		if err == nil {
			body = data
		} else if !errors.Is(err, storage.ErrNotFound) {
			s.internal(w, r, err)
			return
		}
	}
	if body == nil { // no stored file yet: build it from the segments
		text, err := vtt.Build(t.Segments, vtt.Options{})
		if err != nil {
			s.internal(w, r, err)
			return
		}
		body = []byte(text)
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	_, _ = w.Write(body)
}

func (s *server) getChapters(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadVideo(w, r)
	if !ok {
		return
	}
	set, err := s.Repo.GetChapters(r.Context(), v.ID)
	if errors.Is(err, store.ErrNotFound) {
		problem(w, r, http.StatusNotFound, "not_found", "no chapters yet")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, artifact.Chapters{SchemaVersion: artifact.SchemaVersion, VideoID: v.ID.String(),
		TranscriptVersion: set.TranscriptVersion, Model: set.Model, Chapters: set.Chapters})
}

func (s *server) getQuiz(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadVideo(w, r)
	if !ok {
		return
	}
	set, err := s.Repo.GetQuiz(r.Context(), v.ID)
	if errors.Is(err, store.ErrNotFound) {
		problem(w, r, http.StatusNotFound, "not_found", "no quiz yet")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, artifact.Quiz{SchemaVersion: artifact.SchemaVersion, VideoID: v.ID.String(),
		TranscriptVersion: set.TranscriptVersion, Model: set.Model, Questions: set.Questions})
}
