package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/rag"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/search"
)

type searchHit struct {
	VideoID    string  `json:"video_id"`
	SegmentIdx *int    `json:"segment_idx"`
	StartS     float64 `json:"start_s"`
	EndS       float64 `json:"end_s"`
	Snippet    string  `json:"snippet"`
	Score      float64 `json:"score"`
	Match      string  `json:"match"`
}

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	if s.limited(w, r, s.SearchLimit) {
		return
	}
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if text == "" || utf8.RuneCountInString(text) > 500 {
		problem(w, r, http.StatusBadRequest, "invalid_input", "q must be 1 to 500 characters")
		return
	}
	limit, ok := intParam(w, r, "limit", 20, 1, 50)
	if !ok {
		return
	}
	query := search.Query{Text: text, Limit: limit, IncludePrivate: s.isAdmin(r)}
	if v := q.Get("video_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			problem(w, r, http.StatusBadRequest, "invalid_input", "video_id must be a UUID")
			return
		}
		query.VideoID = &id
	}
	if l := q.Get("lang"); l != "" {
		if l != "bn" && l != "en" {
			problem(w, r, http.StatusBadRequest, "invalid_input", "lang must be bn or en")
			return
		}
		query.Lang = &l
	}
	svc := s.Search
	if svc == nil {
		svc = &search.Service{Repo: s.Repo, Logger: s.Logger}
	}
	res, err := svc.Search(r.Context(), query)
	if errors.Is(err, search.ErrEmptyQuery) {
		problem(w, r, http.StatusBadRequest, "invalid_input", "q has no searchable text")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	hits := make([]searchHit, len(res))
	for i, h := range res {
		hits[i] = searchHit{VideoID: h.VideoID.String(), SegmentIdx: h.SegmentIdx, StartS: h.StartS, EndS: h.EndS,
			Snippet: h.Snippet, Score: h.Score, Match: h.Match}
	}
	writeJSON(w, http.StatusOK, map[string]any{"query": text, "hits": hits})
}

type askRequest struct {
	Question string `json:"question"`
	Lang     string `json:"lang"`
}

// ask answers with JSON, or streams SSE events token, citations, done (or error).
func (s *server) ask(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadVideo(w, r)
	if !ok {
		return
	}
	if s.Asker == nil {
		problem(w, r, http.StatusServiceUnavailable, "model_unavailable", "ask is not configured")
		return
	}
	var in askRequest
	if !decode(w, r, &in) {
		return
	}
	in.Question = strings.TrimSpace(in.Question)
	if in.Question == "" || utf8.RuneCountInString(in.Question) > 1000 {
		problem(w, r, http.StatusBadRequest, "invalid_input", "question must be 1 to 1000 characters")
		return
	}
	if in.Lang == "" {
		in.Lang = "bn"
	}
	if in.Lang != "bn" && in.Lang != "en" {
		problem(w, r, http.StatusBadRequest, "invalid_input", "lang must be bn or en")
		return
	}
	if s.limited(w, r, s.AskLimit) {
		return
	}
	ctx := r.Context()
	if !wantsSSE(r) {
		ans, err := s.Asker.Ask(ctx, v.ID, in.Question, in.Lang, nil)
		if errors.Is(err, rag.ErrNoTranscript) {
			problem(w, r, http.StatusNotFound, "not_found", "the video has no transcript yet")
			return
		}
		if err != nil {
			s.Logger.Error("ask failed", "video", v.ID, "err", err)
			problem(w, r, http.StatusServiceUnavailable, "model_unavailable", "the language model is not available; try again later")
			return
		}
		writeJSON(w, http.StatusOK, ans)
		return
	}
	sse, ok := newSSE(w)
	if !ok {
		problem(w, r, http.StatusInternalServerError, "internal", "streaming not supported")
		return
	}
	ans, err := s.Asker.Ask(ctx, v.ID, in.Question, in.Lang, func(tok string) error {
		b, _ := json.Marshal(map[string]string{"text": tok})
		return sse.send("token", b)
	})
	if err != nil {
		p := Problem{Type: "about:blank", Title: "Service Unavailable", Status: http.StatusServiceUnavailable,
			Code: "model_unavailable", Detail: "the language model is not available; try again later"}
		if errors.Is(err, rag.ErrNoTranscript) {
			p = Problem{Type: "about:blank", Title: "Not Found", Status: http.StatusNotFound, Code: "not_found",
				Detail: "the video has no transcript yet"}
		}
		b, _ := json.Marshal(p)
		_ = sse.send("error", b)
		return
	}
	cites, _ := json.Marshal(ans.Citations)
	_ = sse.send("citations", cites)
	done, _ := json.Marshal(ans)
	_ = sse.send("done", done)
}
