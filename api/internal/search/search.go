// Package search is hybrid search: Postgres full-text + trigram on one side, pgvector on the
// other, fused with Reciprocal Rank Fusion (DESIGN.md section 5).
package search

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// RRFK is the RRF constant: score = sum(1 / (K + rank)).
const RRFK = 60

// Depth is how many results each list contributes.
const Depth = 50

// Match kinds.
const (
	MatchFTS    = "fts"
	MatchVector = "vector"
	MatchBoth   = "both"
)

// Fused is one fused result.
type Fused struct {
	Hit   store.Hit // the best text for display (the FTS hit when there is one)
	Score float64
	Match string
	// Text and Vector keep the raw hits from each list (zero value when absent).
	Text, Vector     store.Hit
	InText, InVector bool
}

// Key identifies the same place in both lists.
type Key func(store.Hit) string

// BySegment keys a hit by video and first segment.
func BySegment(h store.Hit) string { return h.VideoID.String() + ":" + itoa(h.SegmentIdx) }

// ByChunk keys a hit by video and chunk.
func ByChunk(h store.Hit) string { return h.VideoID.String() + ":c" + itoa(h.ChunkIdx) }

// Fuse merges two ranked lists with RRF. Ties keep the earlier start time first.
func Fuse(text, vector []store.Hit, key Key) []Fused {
	byKey := map[string]*Fused{}
	var order []string
	add := func(list []store.Hit, isText bool) {
		for rank, h := range list {
			k := key(h)
			f, ok := byKey[k]
			if !ok {
				f = &Fused{Hit: h}
				byKey[k] = f
				order = append(order, k)
			}
			f.Score += 1.0 / float64(RRFK+rank+1)
			if isText {
				f.InText, f.Text, f.Hit = true, h, h
			} else {
				f.InVector, f.Vector = true, h
			}
		}
	}
	add(text, true)
	add(vector, false)
	out := make([]Fused, 0, len(order))
	for _, k := range order {
		f := byKey[k]
		switch {
		case f.InText && f.InVector:
			f.Match = MatchBoth
		case f.InText:
			f.Match = MatchFTS
		default:
			f.Match = MatchVector
		}
		out = append(out, *f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Hit.StartS < out[j].Hit.StartS
	})
	return out
}

// Query is a search request.
type Query struct {
	Text           string
	VideoID        *uuid.UUID
	Lang           *string
	Limit          int
	IncludePrivate bool
}

// Result is one search hit for the API.
type Result struct {
	VideoID    uuid.UUID
	SegmentIdx *int
	StartS     float64
	EndS       float64
	Snippet    string
	Score      float64
	Match      string
}

// Service runs hybrid search. Embedder may be nil (then search is text only).
type Service struct {
	Repo     store.Repo
	Embedder embed.Embedder
	Logger   *slog.Logger
}

// ErrEmptyQuery is returned for a query with no searchable text.
var ErrEmptyQuery = errors.New("search: empty query")

// Search normalises the query, runs both searches and fuses them. If the embedder fails
// (inference service down), it falls back to text search only.
func (s *Service) Search(ctx context.Context, q Query) ([]Result, error) {
	norm := normalize.Strict(q.Text)
	if norm == "" {
		return nil, ErrEmptyQuery
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	f := store.SearchFilter{Query: norm, VideoID: q.VideoID, Lang: q.Lang, IncludePrivate: q.IncludePrivate, Limit: Depth}
	text, err := s.Repo.SearchSegmentsText(ctx, f)
	if err != nil {
		return nil, err
	}
	vector := s.vectorHits(ctx, f, q.Text)
	fused := Fuse(text, vector, BySegment)
	if len(fused) > limit {
		fused = fused[:limit]
	}
	out := make([]Result, len(fused))
	for i, h := range fused {
		idx := h.Hit.SegmentIdx
		out[i] = Result{VideoID: h.Hit.VideoID, SegmentIdx: &idx, StartS: h.Hit.StartS, EndS: h.Hit.EndS,
			Snippet: Snippet(h.Hit.Text, 200), Score: h.Score, Match: h.Match}
	}
	return out, nil
}

func (s *Service) vectorHits(ctx context.Context, f store.SearchFilter, raw string) []store.Hit {
	if s.Embedder == nil {
		return nil
	}
	vecs, err := s.Embedder.Embed(ctx, []string{normalize.Display(raw)}, embed.KindQuery)
	if err == nil && len(vecs) == 1 {
		var hits []store.Hit
		hits, err = s.Repo.SearchChunksVector(ctx, f, vecs[0], s.Embedder.Model())
		if err == nil {
			return hits
		}
	}
	if s.Logger != nil {
		s.Logger.Warn("vector search skipped, using text search only", "err", err)
	}
	return nil
}

// Snippet cuts text to at most n runes at a space.
func Snippet(text string, n int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= n {
		return string(r)
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return cut + "…"
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	p := len(b)
	for i > 0 {
		p--
		b[p] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		p--
		b[p] = '-'
	}
	return string(b[p:])
}
