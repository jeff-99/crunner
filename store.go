package crunner

import (
	"context"
	"errors"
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

	Count           int
	SuccessfulCount int
	ErrorCount      int

	LastRunTime           time.Time
	LastSuccessfulRunTime time.Time
	LastErroredRunTime    time.Time
	// LastError is the text of the last error; error values themselves are not saved.
	LastError string
}

// Outcome is how an invocation ended.
type Outcome int

const (
	Succeeded Outcome = iota
	Failed
	Skipped
)

// InvocationRecord describes one executed attempt or one invocation skipped for drift. A store may write
// it to a log.
type InvocationRecord struct {
	TaskID string
	Tags   map[string]string
	// InvocationID is shared by all attempts of an invocation and Attempt numbers them from 1. A skipped
	// invocation is attempt 1.
	InvocationID string
	Attempt      int
	Window       Window
	// ExpectedTriggerTime is when the invocation was due: the end of its window.
	ExpectedTriggerTime time.Time
	Outcome             Outcome
	// Error is the text of the invocation's error when Outcome is Failed.
	Error string
	// Annotations are what the task recorded with Invocation.Annotate, including when it failed or
	// panicked. A skipped invocation has none.
	Annotations map[string]string
	// Started and Finished are set for executed invocations, SkippedAt for skipped ones.
	Started   time.Time
	Finished  time.Time
	SkippedAt time.Time
}

// StateStore saves the progress of tasks so that they resume from their last successful window after a
// restart or a re-registration, and receives a record of every invocation.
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

func (m *MemoryStateStore) Load(_ context.Context, taskID string) (TaskState, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.states[taskID]
	return state, ok, nil
}

func (m *MemoryStateStore) Record(_ context.Context, state TaskState, _ InvocationRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[state.TaskID] = state
	return nil
}

func (m *MemoryStateStore) Delete(_ context.Context, taskID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.states, taskID)
	return nil
}
