package aitasks

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/llm"
)

func segments(n int) []artifact.Segment {
	segs := make([]artifact.Segment, n)
	for i := range segs {
		segs[i] = artifact.Segment{Idx: i, StartS: float64(i * 5), EndS: float64(i*5 + 5),
			Text: fmt.Sprintf("আজকে আমরা loop নিয়ে কথা বলব অংশ %d", i), Lang: "mixed"}
	}
	return segs
}

func TestChaptersWithFake(t *testing.T) {
	segs := segments(40) // 200 s
	chs, res, err := Chapters(context.Background(), llm.Fake{}, segs, 200)
	require.NoError(t, err)
	assert.Equal(t, "fake", res.Model)
	require.GreaterOrEqual(t, len(chs), 1)
	assert.Equal(t, 0.0, chs[0].StartS)
	assert.Equal(t, 200.0, chs[len(chs)-1].EndS)
	require.NoError(t, artifact.ValidateChapters(chs))
}

func TestParseChaptersSnapsSortsAndFixesFirst(t *testing.T) {
	segs := segments(20) // starts 0,5,...,95
	answer := "Here you go:\n```json\n" + `{"chapters":[
	 {"start_s":51.2,"title_bn":"দ্বিতীয়","title_en":"Second"},
	 {"start_s":3,"title_bn":"প্রথম"},
	 {"start_s":52,"title_bn":"duplicate"},
	 {"start_s":500,"title_bn":"outside"},
	 {"start_s":70,"title_bn":""}]}` + "\n```"
	chs, err := ParseChapters(answer, segs, 100)
	require.NoError(t, err)
	require.Len(t, chs, 2)
	assert.Equal(t, 0.0, chs[0].StartS) // first chapter moved to the first segment
	assert.Equal(t, "প্রথম", chs[0].TitleBn)
	assert.Equal(t, 50.0, chs[1].StartS) // snapped
	assert.Equal(t, 100.0, chs[1].EndS)
	require.NotNil(t, chs[1].TitleEn)
	assert.Equal(t, "Second", *chs[1].TitleEn)
}

func TestParseChaptersRejectsGarbage(t *testing.T) {
	_, err := ParseChapters("I cannot help with that.", segments(3), 15)
	assert.ErrorIs(t, err, ErrBadAnswer)
	_, err = ParseChapters(`{"chapters":[]}`, segments(3), 15)
	assert.ErrorIs(t, err, ErrBadAnswer)
}

func TestQuizWithFakeAndValidation(t *testing.T) {
	segs := segments(40)
	chs, _, err := Chapters(context.Background(), llm.Fake{}, segs, 200)
	require.NoError(t, err)
	qs, _, err := Quiz(context.Background(), llm.Fake{}, chs, segs, 1)
	require.NoError(t, err)
	require.Len(t, qs, len(chs))
	for _, q := range qs {
		assert.NoError(t, artifact.ValidateQuestion(q))
	}

	bad := `{"questions":[
	 {"chapter_idx":0,"question":"ঠিক?","options":["a","b"],"answer_idx":5},
	 {"chapter_idx":9,"question":"কোন অধ্যায়?","options":["a","b"],"answer_idx":0},
	 {"chapter_idx":0,"question":"What is a loop?","options":["x","y","z"],"answer_idx":1,"source_start_s":2,"source_end_s":9}]}`
	got, err := ParseQuiz(bad, chs, segs)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "en", got[0].Lang)
	assert.Equal(t, "q1", got[0].ID)
	assert.Equal(t, 0.0, got[0].Source.StartS) // snapped to a segment start
}

func TestTranslateBatchesAndKeepsTimes(t *testing.T) {
	segs := segments(90)
	calls := 0
	p := llm.Fake{}
	counting := countingProvider{Provider: p, calls: &calls}
	out, _, err := Translate(context.Background(), counting, segs)
	require.NoError(t, err)
	require.Len(t, out, 90)
	assert.Equal(t, 3, calls)
	assert.Equal(t, segs[42].StartS, out[42].StartS)
	assert.Equal(t, "en", out[42].Lang)
	assert.Contains(t, out[42].Text, "[en]")

	_, err = ParseTranslation(`{"items":[{"idx":0,"text":"hi"}]}`, segs[:2])
	assert.ErrorIs(t, err, ErrBadAnswer)
}

type countingProvider struct {
	llm.Provider
	calls *int
}

func (c countingProvider) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	*c.calls++
	return c.Provider.Complete(ctx, r)
}
