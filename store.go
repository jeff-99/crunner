package crunner

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrTaskNotFound is returned (wrapped) by RemoveTask when no task with the given ID is registered.
var ErrTaskNotFound = errors.New("task not found")

// TaskState is the progress of a task that a StateStore saves and restores. It is keyed by task ID.
type TaskState struct {
	TaskID string
	// Tags are the task's tags at the time of saving; see WithTags.
	Tags map[string]string
	// CoveredUntil is the start of the task's next window: the end of its last successful window.
	CoveredUntil time.Time

	Count     int
	Succeeded int
	Failed    int

	LastRun     time.Time
	LastSuccess time.Time
	LastFailure time.Time
	// LastError is the text of the last error; error values themselves are not saved.
	LastError string
}

// Outcome is how an invocation ended.
type Outcome int

const (
	// OutcomeSucceeded means the invocation's task returned nil.
	OutcomeSucceeded Outcome = iota
	// OutcomeFailed means the invocation's task returned an error, panicked or timed out.
	OutcomeFailed
	// OutcomeSkipped means the invocation was skipped because it would have started more than MaxDrift late.
	OutcomeSkipped
	// OutcomeAbandoned means a retry of the invocation was dropped before it started, because it waited in the
	// ready queue longer than the task's MaxDrift allows. Nothing ran for this attempt: the failure of the
	// invocation's last executed attempt is its final outcome. A store that switches over Outcome must
	// handle this value.
	OutcomeAbandoned
)

// String returns "succeeded", "failed", "skipped" or "abandoned".
func (o Outcome) String() string {
	switch o {
	case OutcomeSucceeded:
		return "succeeded"
	case OutcomeFailed:
		return "failed"
	case OutcomeSkipped:
		return "skipped"
	case OutcomeAbandoned:
		return "abandoned"
	}
	return fmt.Sprintf("Outcome(%d)", int(o))
}

// InvocationRecord describes one executed attempt, one invocation skipped for drift, or one retry that was
// dropped before it started (OutcomeAbandoned, which has no start or finish time). A store may write it to a
// log.
type InvocationRecord struct {
	TaskID string
	Tags   map[string]string
	// ID identifies the invocation and is shared by all its attempts; Attempt numbers them from 1. A skipped
	// invocation is attempt 1.
	ID      string
	Attempt int
	Window  Window
	// ExpectedAt is when the invocation was due: the end of its window.
	ExpectedAt time.Time
	Outcome    Outcome
	// Error is the text of the invocation's error when Outcome is Failed.
	Error string
	// Annotations are what the task recorded with Invocation.Annotate, including when it failed or
	// panicked. A skipped invocation has none.
	Annotations map[string]string
	// StartedAt and FinishedAt are set for executed invocations, SkippedAt for skipped ones.
	StartedAt  time.Time
	FinishedAt time.Time
	SkippedAt  time.Time
}

// StateStore saves the progress of tasks so that they resume from their last successful window after a
// restart or a re-registration, and receives a record of every invocation. A store must handle every
// Outcome, including OutcomeAbandoned.
//
// Delivery is at-least-once: a crash between a run finishing and Record returning, or a failed Record,
// makes the window run again, so tasks should be idempotent per window. Calls are made on the scheduler's
// main loop with a context bounded by the schedule timeout (Load, Record) or by the caller (Delete); a
// store must be fast and respect its context, because a slow store delays every task.
type StateStore interface {
	// Load returns the saved state of a task, and false when there is none.
	Load(ctx context.Context, taskID string) (state TaskState, found bool, err error)
	// Record saves the task's new state and receives the record of the run or skip that caused it,
	// in one call so that a store can save both atomically.
	Record(ctx context.Context, state TaskState, run InvocationRecord) error
	// Delete removes the saved state of a task.
	Delete(ctx context.Context, taskID string) error
}

// MemoryStateStore is the default StateStore. It keeps each task's latest state in memory and no run log,
// so it never grows beyond one entry per task ID and is lost when the process exits.
type MemoryStateStore struct {
	mu     sync.Mutex
	states map[string]TaskState
}

// NewMemoryStateStore returns an empty in-memory store.
func NewMemoryStateStore() *MemoryStateStore {
	return &MemoryStateStore{states: make(map[string]TaskState)}
}

// Load returns the task's saved state, and false when there is none.
func (m *MemoryStateStore) Load(_ context.Context, taskID string) (TaskState, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.states[taskID]
	return state, ok, nil
}

// Record keeps state as the task's latest state and discards the invocation record.
func (m *MemoryStateStore) Record(_ context.Context, state TaskState, _ InvocationRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[state.TaskID] = state
	return nil
}

// Delete forgets the task's saved state.
func (m *MemoryStateStore) Delete(_ context.Context, taskID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.states, taskID)
	return nil
}
