package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/jobstate"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

type stepJSON struct {
	Step       string     `json:"step"`
	State      string     `json:"state"`
	StepKey    string     `json:"step_key,omitempty"`
	Attempts   int        `json:"attempts"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Error      *string    `json:"error"`
}

// jobJSON is contracts/schemas/job.schema.json.
type jobJSON struct {
	ID         string     `json:"id"`
	VideoID    string     `json:"video_id"`
	Pipeline   string     `json:"pipeline"`
	State      string     `json:"state"`
	EstCostUSD float64    `json:"est_cost_usd"`
	Error      *string    `json:"error"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Steps      []stepJSON `json:"steps"`
}

func toJobJSON(j store.Job) jobJSON {
	out := jobJSON{ID: j.ID.String(), VideoID: j.VideoID.String(), Pipeline: j.Pipeline, State: string(j.State),
		Error: j.Error, CreatedAt: j.CreatedAt.UTC(), FinishedAt: utc(j.FinishedAt), Steps: []stepJSON{}}
	for _, s := range j.Steps {
		out.Steps = append(out.Steps, stepJSON{Step: s.Name, State: string(s.State), StepKey: s.Key, Attempts: s.Attempts,
			StartedAt: utc(s.StartedAt), FinishedAt: utc(s.FinishedAt), Error: s.Error})
	}
	return out
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (s *server) loadJob(w http.ResponseWriter, r *http.Request) (store.Job, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, r, http.StatusNotFound, "not_found", "job not found")
		return store.Job{}, false
	}
	j, err := s.Repo.GetJob(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		problem(w, r, http.StatusNotFound, "not_found", "job not found")
		return j, false
	}
	if err != nil {
		s.internal(w, r, err)
		return j, false
	}
	return j, true
}

func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	if j, ok := s.loadJob(w, r); ok {
		writeJSON(w, http.StatusOK, toJobJSON(j))
	}
}

// cancelJob moves a job that is not final to "cancelled". The worker drops its next step.
func (s *server) cancelJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	for try := 0; try < 3; try++ {
		if j.State.IsFinal() {
			problem(w, r, http.StatusConflict, "conflict", "the job already ended ("+string(j.State)+")")
			return
		}
		if err := jobstate.CheckJob(j.State, jobstate.JobCancelled); err != nil {
			problem(w, r, http.StatusConflict, "conflict", err.Error())
			return
		}
		now := time.Now()
		msg := "cancelled by admin"
		err := s.Repo.SetJobState(ctx, j.ID, j.State, jobstate.JobCancelled, &msg, &now)
		if err == nil {
			status := store.VideoNew
			if _, terr := s.Repo.CurrentTranscript(ctx, j.VideoID, "bn"); terr == nil {
				status = store.VideoReadyPartial
			}
			_ = s.Repo.SetVideoStatus(ctx, j.VideoID, status)
			writeJSON(w, http.StatusAccepted, map[string]string{"status": "cancel_requested"})
			return
		}
		if !errors.Is(err, store.ErrConflict) {
			s.internal(w, r, err)
			return
		}
		if j, err = s.Repo.GetJob(ctx, j.ID); err != nil { // the state moved; read it again
			s.internal(w, r, err)
			return
		}
	}
	problem(w, r, http.StatusConflict, "conflict", "the job is changing state; try again")
}

// jobEvents streams the job as SSE events named "job" until it reaches a final state.
func (s *server) jobEvents(w http.ResponseWriter, r *http.Request) {
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	sse, ok := newSSE(w)
	if !ok {
		problem(w, r, http.StatusInternalServerError, "internal", "streaming not supported")
		return
	}
	ctx := r.Context()
	var last []byte
	ticker := time.NewTicker(s.EventsPoll)
	defer ticker.Stop()
	for {
		body, _ := json.Marshal(toJobJSON(j))
		if !bytes.Equal(body, last) {
			if err := sse.send("job", body); err != nil {
				return
			}
			last = body
		}
		if j.State.IsFinal() {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		fresh, err := s.Repo.GetJob(ctx, j.ID)
		if err != nil {
			s.Logger.Warn("job events: read failed", "job", j.ID, "err", err)
			continue
		}
		j = fresh
	}
}
