// Package rag answers questions about one lecture with timestamp citations
// (DESIGN.md section 5, "Ask (RAG) flow").
//
//	question -> normalise -> hybrid search on chunks (top 8)
//	         -> weak retrieval: answer "not found" without calling the LLM
//	         -> prompt with numbered chunks [1]..[n] and their times
//	         -> the LLM cites like [3]; the server maps [3] to a time span
//	         -> citations to chunks that were not in the prompt are dropped
package rag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/embed"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/normalize"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/search"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// PromptVersion of the ask prompt.
const PromptVersion = "ask-v1"

// notFoundToken is what the LLM must answer when the context has no answer.
const notFoundToken = "NOT_FOUND"

// Citation maps an [n] marker to a time span.
type Citation struct {
	N      int     `json:"n"`
	StartS float64 `json:"start_s"`
	EndS   float64 `json:"end_s"`
	Quote  *string `json:"quote"`
}

// Answer is the AskResponse body.
type Answer struct {
	Answer    string     `json:"answer"`
	NotFound  bool       `json:"not_found"`
	Citations []Citation `json:"citations"`
	Model     string     `json:"model"`
	Cached    bool       `json:"cached"`
}

// Asker answers questions.
type Asker struct {
	Repo     store.Repo
	Embedder embed.Embedder // may be nil (text retrieval only)
	LLM      llm.Provider
	TopK     int     // chunks in the prompt (default 8)
	MinCos   float64 // vector-only hits below this cosine count as weak (default 0.35)
	CacheTTL time.Duration

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	answer Answer
	until  time.Time
}

// ErrNoTranscript means the video has no transcript yet.
var ErrNoTranscript = errors.New("rag: the video has no transcript yet")

type contextChunk struct {
	N    int
	Hit  store.Hit
	Text string
}

// Ask answers question about videoID. onToken (optional) gets the answer as it streams.
// The returned Answer has the final text and the checked citations.
func (a *Asker) Ask(ctx context.Context, videoID uuid.UUID, question, lang string, onToken func(string) error) (Answer, error) {
	start := time.Now()
	if lang != "en" {
		lang = "bn"
	}
	tr, err := a.Repo.CurrentTranscript(ctx, videoID, "bn")
	if errors.Is(err, store.ErrNotFound) {
		return Answer{}, ErrNoTranscript
	}
	if err != nil {
		return Answer{}, err
	}
	norm := normalize.Strict(question)
	cacheKey := fmt.Sprintf("%s|%d|%s|%s|%s", videoID, tr.Version, lang, a.LLM.ID(), norm)
	if ans, ok := a.fromCache(cacheKey); ok {
		if onToken != nil {
			if err := onToken(ans.Answer); err != nil {
				return ans, err
			}
		}
		return ans, nil
	}

	chunks, err := a.retrieve(ctx, videoID, question, norm)
	if err != nil {
		return Answer{}, err
	}
	if len(chunks) == 0 {
		ans := Answer{Answer: notFoundText(lang), NotFound: true, Citations: []Citation{}, Model: a.LLM.ID()}
		if onToken != nil {
			if err := onToken(ans.Answer); err != nil {
				return ans, err
			}
		}
		a.log(ctx, videoID, question, ans, start, llm.Response{})
		return ans, nil
	}

	req := BuildRequest(question, lang, chunks)
	guard := &prefixGuard{onToken: onToken}
	res, err := a.LLM.Stream(ctx, req, guard.write)
	if err != nil {
		return Answer{}, err
	}
	ans := Finalize(res.Text, chunks, lang)
	ans.Model = res.Model
	if ans.Model == "" {
		ans.Model = a.LLM.ID()
	}
	if err := guard.flush(ans); err != nil {
		return ans, err
	}
	a.toCache(cacheKey, ans)
	a.log(ctx, videoID, question, ans, start, res)
	return ans, nil
}

func (a *Asker) retrieve(ctx context.Context, videoID uuid.UUID, raw, norm string) ([]contextChunk, error) {
	if norm == "" {
		return nil, nil
	}
	f := store.SearchFilter{Query: norm, VideoID: &videoID, IncludePrivate: true, Limit: search.Depth}
	text, err := a.Repo.SearchChunksText(ctx, f)
	if err != nil {
		return nil, err
	}
	var vector []store.Hit
	if a.Embedder != nil {
		if vecs, err := a.Embedder.Embed(ctx, []string{normalize.Display(raw)}, embed.KindQuery); err == nil && len(vecs) == 1 {
			vector, _ = a.Repo.SearchChunksVector(ctx, f, vecs[0], a.Embedder.Model())
		}
	}
	minCos := a.MinCos
	if minCos == 0 {
		minCos = 0.35
	}
	fused := search.Fuse(text, vector, search.ByChunk)
	k := a.TopK
	if k <= 0 {
		k = 8
	}
	var out []contextChunk
	for _, f := range fused {
		if !f.InText && f.Vector.Score < minCos {
			continue // weak: vector-only and not similar enough
		}
		out = append(out, contextChunk{Hit: f.Hit, Text: f.Hit.Text})
		if len(out) == k {
			break
		}
	}
	// Number the chunks in time order; it reads better for the model and the user.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Hit.StartS < out[j].Hit.StartS })
	for i := range out {
		out[i].N = i + 1
	}
	return out, nil
}

const systemBn = `You answer questions about one lecture. Use only the numbered context below.
- Answer in %s, in 1 to 4 short sentences.
- After each fact, cite the context number like [2]. Only use numbers from the context.
- If the context does not answer the question, reply with exactly NOT_FOUND.`

// BuildRequest builds the LLM request. Context lines look like "[1] (12.000-55.000) text".
func BuildRequest(question, lang string, chunks []contextChunk) llm.Request {
	langName := "Bangla"
	if lang == "en" {
		langName = "English"
	}
	var b strings.Builder
	b.WriteString("Context:\n")
	for _, c := range chunks {
		fmt.Fprintf(&b, "[%d] (%.3f-%.3f) %s\n", c.N, c.Hit.StartS, c.Hit.EndS, oneLine(c.Text))
	}
	fmt.Fprintf(&b, "\nQuestion: %s", strings.TrimSpace(question))
	return llm.Request{Task: llm.TaskAsk, PromptVersion: PromptVersion, Temperature: 0.1, MaxTokens: 400,
		Messages: []llm.Message{{Role: llm.RoleSystem, Content: fmt.Sprintf(systemBn, langName)},
			{Role: llm.RoleUser, Content: b.String()}}}
}

var marker = regexp.MustCompile(`\[(\d+)\]`)

// Finalize turns the raw LLM text into an Answer: it keeps only citations to chunks that were
// in the prompt (and removes the other markers from the text).
func Finalize(text string, chunks []contextChunk, lang string) Answer {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, notFoundToken) {
		return Answer{Answer: notFoundText(lang), NotFound: true, Citations: []Citation{}}
	}
	byN := map[int]contextChunk{}
	for _, c := range chunks {
		byN[c.N] = c
	}
	seen := map[int]bool{}
	cites := []Citation{}
	clean := marker.ReplaceAllStringFunc(text, func(m string) string {
		n, _ := strconv.Atoi(m[1 : len(m)-1])
		c, ok := byN[n]
		if !ok {
			return ""
		}
		if !seen[n] {
			seen[n] = true
			q := search.Snippet(c.Text, 120)
			cites = append(cites, Citation{N: n, StartS: c.Hit.StartS, EndS: c.Hit.EndS, Quote: &q})
		}
		return m
	})
	clean = strings.Join(strings.Fields(clean), " ")
	sort.Slice(cites, func(i, j int) bool { return cites[i].N < cites[j].N })
	return Answer{Answer: clean, Citations: cites}
}

func notFoundText(lang string) string {
	if lang == "en" {
		return "This lecture does not answer that question."
	}
	return "এই লেকচারে এই প্রশ্নের উত্তর পাওয়া যায়নি।"
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// prefixGuard holds back streamed tokens while they could still be "NOT_FOUND", so the user
// never sees that token. After that, tokens pass straight through.
type prefixGuard struct {
	onToken func(string) error
	buf     strings.Builder
	open    bool
}

func (g *prefixGuard) write(tok string) error {
	if g.onToken == nil {
		return nil
	}
	if g.open {
		return g.onToken(tok)
	}
	g.buf.WriteString(tok)
	held := strings.TrimSpace(g.buf.String())
	if strings.HasPrefix(notFoundToken, held) || strings.HasPrefix(held, notFoundToken) {
		return nil // still ambiguous, or it is NOT_FOUND
	}
	g.open = true
	return g.onToken(g.buf.String())
}

// flush sends the not-found text when the answer was NOT_FOUND (or very short and held back).
func (g *prefixGuard) flush(ans Answer) error {
	if g.onToken == nil || g.open {
		return nil
	}
	return g.onToken(ans.Answer)
}

func (a *Asker) fromCache(key string) (Answer, bool) {
	if a.CacheTTL <= 0 {
		return Answer{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.cache[key]
	if !ok || time.Now().After(c.until) {
		return Answer{}, false
	}
	ans := c.answer
	ans.Cached = true
	return ans, true
}

func (a *Asker) toCache(key string, ans Answer) {
	if a.CacheTTL <= 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cache == nil || len(a.cache) > 10_000 {
		a.cache = map[string]cached{}
	}
	a.cache[key] = cached{answer: ans, until: time.Now().Add(a.CacheTTL)}
}

func (a *Asker) log(ctx context.Context, videoID uuid.UUID, q string, ans Answer, start time.Time, res llm.Response) {
	cites, _ := json.Marshal(ans.Citations)
	_ = a.Repo.LogQA(ctx, store.QALog{VideoID: videoID, Question: q, Answer: ans.Answer, Citations: cites,
		NotFound: ans.NotFound, Model: ans.Model, LatencyMS: int(time.Since(start).Milliseconds()),
		TokensIn: res.TokensIn, TokensOut: res.TokensOut})
}
