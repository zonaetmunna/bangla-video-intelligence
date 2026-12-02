package vtt

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/artifact"
)

func TestContractExampleIsValid(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "subtitles", "example.bn.vtt"))
	require.NoError(t, err)
	assert.NoError(t, Validate(string(raw)))
}

func TestBuild(t *testing.T) {
	segs := []artifact.Segment{
		{Idx: 0, StartS: 0, EndS: 3.2, Text: "আজকের ক্লাসে আমরা loop নিয়ে কথা বলব।"},
		{Idx: 1, StartS: 3.4, EndS: 7.9, Text: "a < b & c"},
	}
	out, err := Build(segs, Options{TimestampMap: true})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "WEBVTT\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:0\n"))
	assert.Contains(t, out, "\n0\n00:00:00.000 --> 00:00:03.200\n")
	assert.Contains(t, out, "a &lt; b &amp; c")
	assert.NoError(t, Validate(out))

	segs[1].EndS = 20
	_, err = Build(segs, Options{})
	assert.Error(t, err)
}

func TestFormatTime(t *testing.T) {
	assert.Equal(t, "00:01:23.400", FormatTime(83.4))
	assert.Equal(t, "01:00:00.001", FormatTime(3600.001))
}

func TestWrap(t *testing.T) {
	lines := Wrap(strings.Repeat("abcd ", 20), MaxLineChars)
	for _, l := range lines {
		assert.LessOrEqual(t, len(l), MaxLineChars)
	}
	assert.Equal(t, []string{"one two"}, Wrap(" one   two ", 42))
}

func TestResegmentSplitsLongAndMergesShort(t *testing.T) {
	long := strings.Repeat("এটি একটি দীর্ঘ বাক্য ", 12)
	segs := []artifact.Segment{
		{StartS: 0, EndS: 0.3, Text: "হ্যাঁ"},
		{StartS: 0.3, EndS: 25, Text: long},
		{StartS: 26, EndS: 26.2, Text: "ok"},
	}
	out := Resegment(segs, 30)
	require.NotEmpty(t, out)
	assert.NoError(t, artifact.ValidateSegments(out))
	vttText, err := Build(out, Options{})
	require.NoError(t, err)
	assert.NoError(t, Validate(vttText))
}

// TestResegmentRandom is a small property test: any input gives a valid VTT.
func TestResegmentRandom(t *testing.T) {
	words := []string{"আমরা", "loop", "নিয়ে", "কথা", "বলব", "for", "i", "শূন্য", "থেকে", "শুরু", "হয়"}
	r := rand.New(rand.NewPCG(1, 2))
	for run := 0; run < 300; run++ {
		var segs []artifact.Segment
		at := 0.0
		for n := r.IntN(12) + 1; n > 0; n-- {
			start := at + r.Float64()*2 - 0.5 // may overlap
			if start < 0 {
				start = 0
			}
			end := start + r.Float64()*15
			var text []string
			for k := r.IntN(30) + 1; k > 0; k-- {
				text = append(text, words[r.IntN(len(words))])
			}
			segs = append(segs, artifact.Segment{StartS: start, EndS: end, Text: strings.Join(text, " ")})
			at = end
		}
		out := Resegment(segs, at)
		require.NoError(t, artifact.ValidateSegments(out), "run %d", run)
		vttText, err := Build(out, Options{})
		require.NoError(t, err, "run %d", run)
		require.NoError(t, Validate(vttText), "run %d", run)
	}
}

func TestFit(t *testing.T) {
	assert.Equal(t, "short text", Fit(" short   text "))
	long := strings.Repeat("translation words ", 10)
	got := Fit(long)
	assert.True(t, strings.HasSuffix(got, "…"))
	assert.LessOrEqual(t, len(Wrap(got, MaxLineChars)), MaxLines)
}
