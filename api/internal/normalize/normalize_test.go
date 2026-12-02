package normalize

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRules(t *testing.T) {
	cases := []struct {
		name, in, display, strict string
	}{
		{"nukta precomposed", "\u09DF", "\u09AF\u09BC", "\u09AF\u09BC"},
		{"khanda ta", "\u09A4\u09CD\u200D", "\u09CE", "\u09CE"},
		{"zwnj kept in display", "a\u200Cb", "a\u200Cb", "ab"},
		{"zero width space removed", "a\u200Bb", "ab", "ab"},
		{"dari and comma", "আমি, তুমি।", "আমি, তুমি।", "আমি তুমি"},
		{"digits", "for 10 বার", "for 10 বার", "for ১০ বার"},
		{"latin case", "Python LOOP", "Python LOOP", "python loop"},
		{"apostrophe", "don't", "don't", "dont"},
		{"space", "  a \t\n b  ", "a b", "a b"},
		// "%" is Unicode punctuation (Po), so strict mode drops it, like the Python twin.
		{"symbols", "৳100 + 5%", "৳100 + 5%", "৳১০০ + ৫"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.display, Display(c.in))
			assert.Equal(t, c.strict, Strict(c.in))
			// Idempotent.
			assert.Equal(t, c.strict, Strict(Strict(c.in)))
		})
	}
}

// TestGoldenCases runs the shared cases (filled by the evals builder). Go and Python must agree.
func TestGoldenCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "normalize", "cases.json"))
	require.NoError(t, err)
	var cases []struct {
		ID      string `json:"id"`
		Input   string `json:"input"`
		Display string `json:"display"`
		Strict  string `json:"strict"`
	}
	require.NoError(t, json.Unmarshal(raw, &cases))
	if len(cases) == 0 {
		t.Skip("contracts/normalize/cases.json has no cases yet")
	}
	for _, c := range cases {
		assert.Equal(t, c.Display, Display(c.Input), "display: %s", c.ID)
		assert.Equal(t, c.Strict, Strict(c.Input), "strict: %s", c.ID)
	}
}

func TestLang(t *testing.T) {
	assert.Equal(t, "bn", Lang("আমরা"))
	assert.Equal(t, "en", Lang("loop"))
	assert.Equal(t, "mixed", Lang("আমরা loop"))
	assert.Equal(t, "bn", Lang("123"))
}
