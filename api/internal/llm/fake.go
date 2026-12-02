package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Fake is the deterministic provider used by tests and as the default. It reads the prompt
// formats that package aitasks and rag write, and returns a valid answer for each task:
//
//   - chapters: lines "[12.300] text" -> {"chapters":[{"start_s","title_bn","title_en","summary"}]}
//   - quiz: blocks "### Chapter 0 [0.000-60.000]" + text -> {"questions":[...]}
//   - translate: a JSON array [{"idx","text"}] -> {"items":[{"idx","text"}]}
//   - ask: context lines "[1] (0.000-50.000) text" -> an answer that cites [1]
//
// Respond, when set, replaces this logic (useful for error tests).
type Fake struct {
	Respond func(Request) (string, error)
}

// ID returns "fake".
func (Fake) ID() string { return "fake" }

// Complete returns a deterministic answer.
func (f Fake) Complete(_ context.Context, req Request) (Response, error) {
	var text string
	var err error
	if f.Respond != nil {
		text, err = f.Respond(req)
	} else {
		text, err = fakeAnswer(req)
	}
	if err != nil {
		return Response{}, err
	}
	in := 0
	for _, m := range req.Messages {
		in += len(strings.Fields(m.Content))
	}
	return Response{Text: text, Model: "fake", TokensIn: in, TokensOut: len(strings.Fields(text))}, nil
}

// Stream sends the answer word by word.
func (f Fake) Stream(ctx context.Context, req Request, onToken func(string) error) (Response, error) {
	res, err := f.Complete(ctx, req)
	if err != nil || onToken == nil {
		return res, err
	}
	words := strings.SplitAfter(res.Text, " ")
	for _, w := range words {
		if err := onToken(w); err != nil {
			return res, err
		}
	}
	return res, nil
}

var (
	lineTime    = regexp.MustCompile(`(?m)^\[(\d+(?:\.\d+)?)\] (.+)$`)
	chapterHead = regexp.MustCompile(`(?m)^### Chapter (\d+) \[(\d+(?:\.\d+)?)-(\d+(?:\.\d+)?)\]\s*\n([^\n]*)`)
	askContext  = regexp.MustCompile(`(?m)^\[(\d+)\] \((\d+(?:\.\d+)?)-(\d+(?:\.\d+)?)\) (.+)$`)
)

func lastUser(req Request) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == RoleUser {
			return req.Messages[i].Content
		}
	}
	return ""
}

func fakeAnswer(req Request) (string, error) {
	user := lastUser(req)
	switch req.Task {
	case TaskChapters:
		return fakeChapters(user)
	case TaskQuiz:
		return fakeQuiz(user)
	case TaskTranslate:
		return fakeTranslate(user)
	case TaskAsk:
		return fakeAsk(user), nil
	default:
		return "fake answer", nil
	}
}

func fakeChapters(user string) (string, error) {
	lines := lineTime.FindAllStringSubmatch(user, -1)
	if len(lines) == 0 {
		return "", fmt.Errorf("fake llm: no transcript lines in the chapters prompt")
	}
	n := max(1, min(5, len(lines)/4))
	if len(lines) >= 3 {
		n = max(n, 3)
	}
	type ch struct {
		StartS  float64 `json:"start_s"`
		TitleBn string  `json:"title_bn"`
		TitleEn string  `json:"title_en"`
		Summary string  `json:"summary"`
	}
	out := struct {
		Chapters []ch `json:"chapters"`
	}{}
	for k := 0; k < n; k++ {
		l := lines[k*len(lines)/n]
		start, _ := strconv.ParseFloat(l[1], 64)
		out.Chapters = append(out.Chapters, ch{
			StartS:  start,
			TitleBn: fmt.Sprintf("অধ্যায় %d: %s", k+1, firstWords(l[2], 4)),
			TitleEn: fmt.Sprintf("Part %d", k+1),
			Summary: firstWords(l[2], 12),
		})
	}
	b, err := json.Marshal(out)
	return string(b), err
}

func fakeQuiz(user string) (string, error) {
	heads := chapterHead.FindAllStringSubmatch(user, -1)
	if len(heads) == 0 {
		return "", fmt.Errorf("fake llm: no chapters in the quiz prompt")
	}
	type q struct {
		ChapterIdx  int      `json:"chapter_idx"`
		Question    string   `json:"question"`
		Options     []string `json:"options"`
		AnswerIdx   int      `json:"answer_idx"`
		Explanation string   `json:"explanation"`
		SourceStart float64  `json:"source_start_s"`
		SourceEnd   float64  `json:"source_end_s"`
	}
	out := struct {
		Questions []q `json:"questions"`
	}{}
	for k, h := range heads {
		idx, _ := strconv.Atoi(h[1])
		start, _ := strconv.ParseFloat(h[2], 64)
		end, _ := strconv.ParseFloat(h[3], 64)
		right := firstWords(h[4], 5)
		if right == "" {
			right = "এই অংশের বিষয়"
		}
		opts := []string{"কোনোটিই নয়", "সবগুলোই", "জানা নেই", right}
		ans := k % 4
		opts[ans], opts[3] = opts[3], opts[ans]
		out.Questions = append(out.Questions, q{
			ChapterIdx: idx, Question: fmt.Sprintf("অধ্যায় %d-এ কী নিয়ে কথা বলা হয়েছে?", idx+1),
			Options: opts, AnswerIdx: ans, Explanation: "শুরুতেই এটি বলা হয়েছে।",
			SourceStart: start, SourceEnd: end,
		})
	}
	b, err := json.Marshal(out)
	return string(b), err
}

func fakeTranslate(user string) (string, error) {
	start := strings.Index(user, "[")
	end := strings.LastIndex(user, "]")
	if start < 0 || end < start {
		return "", fmt.Errorf("fake llm: no JSON array in the translate prompt")
	}
	var items []struct {
		Idx  int    `json:"idx"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(user[start:end+1]), &items); err != nil {
		return "", fmt.Errorf("fake llm: translate input: %w", err)
	}
	for i := range items {
		items[i].Text = "[en] " + items[i].Text
	}
	b, err := json.Marshal(map[string]any{"items": items})
	return string(b), err
}

func fakeAsk(user string) string {
	ctx := askContext.FindAllStringSubmatch(user, -1)
	if len(ctx) == 0 {
		return "NOT_FOUND"
	}
	return fmt.Sprintf("লেকচার অনুযায়ী: %s [%s]", firstWords(ctx[0][4], 12), ctx[0][1])
}

func firstWords(s string, n int) string {
	w := strings.Fields(s)
	if len(w) > n {
		w = w[:n]
	}
	return strings.Join(w, " ")
}
