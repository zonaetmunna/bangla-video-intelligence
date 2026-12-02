package jobstate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type contractFile struct {
	Job  struct{ Transitions map[string][]string } `json:"job"`
	Step struct{ Transitions map[string][]string } `json:"step"`
}

// TestMatchesContract fails if the Go table and contracts/job-states.json drift apart.
func TestMatchesContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "job-states.json"))
	require.NoError(t, err)
	var c contractFile
	require.NoError(t, json.Unmarshal(raw, &c))

	assert.Equal(t, normalise(c.Job.Transitions), normalise(toStrings(JobTransitions)))
	assert.Equal(t, normalise(c.Step.Transitions), normalise(toStrings(StepTransitions)))
}

func TestCheckJob(t *testing.T) {
	assert.NoError(t, CheckJob(JobQueued, JobRunning))
	assert.Error(t, CheckJob(JobReady, JobRunning))
	assert.Error(t, CheckJob("bogus", JobRunning))
	assert.True(t, JobCancelled.IsFinal())
	assert.False(t, JobRunning.IsFinal())
}

func TestCheckStep(t *testing.T) {
	assert.NoError(t, CheckStep(StepFailed, StepRunning))
	assert.Error(t, CheckStep(StepSucceeded, StepRunning))
}

func toStrings[S ~string](m map[S][]S) map[string][]string {
	out := make(map[string][]string, len(m))
	for k, v := range m {
		list := make([]string, 0, len(v))
		for _, s := range v {
			list = append(list, string(s))
		}
		out[string(k)] = list
	}
	return out
}

func normalise(m map[string][]string) map[string][]string {
	for k := range m {
		sort.Strings(m[k])
	}
	return m
}
