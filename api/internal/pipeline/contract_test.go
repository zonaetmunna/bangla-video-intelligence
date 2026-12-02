package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zonaetmunna/bangla-video-intelligence/api/internal/store"
)

// The full pipeline with every AI step on must run the steps in the contract's order.
func TestStepsFollowContractOrder(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "job-states.json"))
	require.NoError(t, err)
	var states struct {
		PipelineOrder []string `json:"pipeline_order"`
		AISteps       []string `json:"ai_steps"`
	}
	require.NoError(t, json.Unmarshal(raw, &states))
	all := store.JobConfig{Chapters: true, Translate: true, Quiz: true}
	assert.Equal(t, states.PipelineOrder, Steps(PipelineFull, all))
	assert.ElementsMatch(t, states.AISteps, AISteps)
}
