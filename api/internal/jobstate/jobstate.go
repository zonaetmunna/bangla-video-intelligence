// Package jobstate is the job and step state machine from contracts/job-states.json.
package jobstate

import "fmt"

// JobState is the state of a whole pipeline run.
type JobState string

// Job states.
const (
	JobQueued         JobState = "queued"
	JobRunning        JobState = "running"
	JobRetryScheduled JobState = "retry_scheduled"
	JobReady          JobState = "ready"
	JobReadyPartial   JobState = "ready_partial"
	JobFailed         JobState = "failed"
	JobCancelled      JobState = "cancelled"
)

// StepState is the state of one step in a job.
type StepState string

// Step states.
const (
	StepPending   StepState = "pending"
	StepRunning   StepState = "running"
	StepSucceeded StepState = "succeeded"
	StepFailed    StepState = "failed"
	StepSkipped   StepState = "skipped"
)

// JobTransitions lists the allowed next states. Keep in sync with contracts/job-states.json
// (a test checks this).
var JobTransitions = map[JobState][]JobState{
	JobQueued:         {JobRunning, JobCancelled},
	JobRunning:        {JobReady, JobReadyPartial, JobFailed, JobRetryScheduled, JobCancelled},
	JobRetryScheduled: {JobRunning, JobFailed, JobCancelled},
	JobReady:          {},
	JobReadyPartial:   {},
	JobFailed:         {},
	JobCancelled:      {},
}

// StepTransitions lists the allowed next step states.
var StepTransitions = map[StepState][]StepState{
	StepPending:   {StepRunning, StepSkipped},
	StepRunning:   {StepSucceeded, StepFailed},
	StepFailed:    {StepRunning},
	StepSucceeded: {},
	StepSkipped:   {},
}

// CheckJob returns an error if the job may not move from one state to the other.
func CheckJob(from, to JobState) error {
	return check(JobTransitions, from, to)
}

// CheckStep returns an error if the step may not move from one state to the other.
func CheckStep(from, to StepState) error {
	return check(StepTransitions, from, to)
}

// IsFinal reports whether no more changes are allowed.
func (s JobState) IsFinal() bool {
	next, ok := JobTransitions[s]
	return ok && len(next) == 0
}

func check[S ~string](table map[S][]S, from, to S) error {
	next, ok := table[from]
	if !ok {
		return fmt.Errorf("unknown state %q", from)
	}
	for _, s := range next {
		if s == to {
			return nil
		}
	}
	return fmt.Errorf("transition %q -> %q is not allowed", from, to)
}
