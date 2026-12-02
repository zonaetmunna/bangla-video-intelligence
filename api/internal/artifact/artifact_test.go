package artifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func examplePath(name string) string {
	return filepath.Join("..", "..", "..", "contracts", "examples", name)
}

func TestContractExamplesDecodeAndValidate(t *testing.T) {
	var tr Transcript
	readJSON(t, examplePath("transcript.bn.json"), &tr)
	assert.NoError(t, ValidateSegments(tr.Segments))

	var ch Chapters
	readJSON(t, examplePath("chapters.json"), &ch)
	assert.NoError(t, ValidateChapters(ch.Chapters))

	var q Quiz
	readJSON(t, examplePath("quiz.json"), &q)
	for _, question := range q.Questions {
		assert.NoError(t, ValidateQuestion(question))
	}

	var idx SearchIndex
	readJSON(t, examplePath("search-index.json"), &idx)
	assert.NotEmpty(t, idx.Documents)
	for _, v := range idx.Videos {
		assert.Regexp(t, VideoIDPattern, v.VideoID)
	}
}

func TestValidateSegmentsRejectsOverlap(t *testing.T) {
	segs := []Segment{
		{Idx: 0, StartS: 0, EndS: 3, Text: "a", Lang: "bn"},
		{Idx: 1, StartS: 2, EndS: 4, Text: "b", Lang: "bn"},
	}
	assert.Error(t, ValidateSegments(segs))
	segs[1].StartS = 3
	assert.NoError(t, ValidateSegments(segs))
	segs[1].Idx = 5
	assert.Error(t, ValidateSegments(segs))
}

func TestValidateQuestion(t *testing.T) {
	q := Question{ID: "q1", Question: "?", Lang: "bn", Options: []string{"a", "b"}, AnswerIdx: 2,
		Source: TimeSpan{StartS: 0, EndS: 1}}
	assert.Error(t, ValidateQuestion(q))
	q.AnswerIdx = 1
	assert.NoError(t, ValidateQuestion(q))
}

func TestRound3(t *testing.T) {
	assert.Equal(t, 1.235, Round3(1.23456))
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, v))
}
