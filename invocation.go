package crunner

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"
)

// Window is the span of time one invocation of a task covers: [Start, End).
type Window struct {
	Start time.Time
	End   time.Time
}

// Duration returns End - Start.
func (w Window) Duration() time.Duration { return w.End.Sub(w.Start) }

// Stats is a task's history before an invocation. Times are zero for "never".
type Stats struct {
	Count       int
	Succeeded   int
	Failed      int
	LastRun     time.Time
	LastSuccess time.Time
	LastFailure time.Time
	LastError   error
}

// InvocationInfo is the read-only view of an invocation that callbacks receive. *Invocation implements it.
type InvocationInfo interface {
	// TaskID is the ID of the task.
	TaskID() string
	// ID identifies the invocation, the work for one window; it is shared by all its attempts.
	ID() string
	// Attempt is the number of this attempt within the invocation, starting at 1.
	Attempt() int
	// Window is the trigger window this invocation covers. It starts where the task's last successful window
	// ended and normally spans one step of the schedule, but spans several after a skip for drift or a failure.
	Window() Window
	// ExpectedAt is when the invocation was due: the end of its window. For a backfill it is when it was scheduled.
	ExpectedAt() time.Time
	// StartedAt is when the invocation started, or for a skipped invocation when the skip was decided.
	StartedAt() time.Time
	// Manual reports whether the invocation was started by Scheduler.RunNow rather than by the task's schedule.
	Manual() bool
	// Tag returns the value of one of the task's tags.
	Tag(key string) (string, bool)
	// Tags returns a copy of the task's tags.
	Tags() map[string]string
	// Stats is the task's history before this invocation.
	Stats() Stats
}

// Invocation is one attempt of an invocation, the work for one window, which has one or more attempts (see
// WithRetry). A task receives it and can annotate the attempt with what it did, for example the ID of
// something it created elsewhere; the annotations belong to this attempt only and reach the state store in
// its InvocationRecord. Everything else about it is read-only, and its statistics are frozen for the whole
// invocation.
type Invocation struct {
	taskID   string
	id       string
	attempt  int
	manual   bool
	window   Window
	expected time.Time
	started  time.Time
	tags     map[string]string
	stats    Stats
	logger   *slog.Logger

	mu          sync.Mutex
	sealed      bool
	annotations map[string]string
}

var _ InvocationInfo = (*Invocation)(nil)

// TaskID is the ID of the task.
func (i *Invocation) TaskID() string { return i.taskID }

// ID identifies the invocation; it is shared by all its attempts.
func (i *Invocation) ID() string { return i.id }

// Attempt is the number of this attempt within the invocation, starting at 1.
func (i *Invocation) Attempt() int { return i.attempt }

// Window is the trigger window this invocation covers.
func (i *Invocation) Window() Window { return i.window }

// ExpectedAt is when the invocation was due: the end of its window, or for a backfill when it was scheduled.
func (i *Invocation) ExpectedAt() time.Time { return i.expected }

// StartedAt is when the invocation started.
func (i *Invocation) StartedAt() time.Time { return i.started }

// Manual reports whether the invocation was started by Scheduler.RunNow rather than by the task's schedule.
func (i *Invocation) Manual() bool { return i.manual }

// Stats is the task's history before this invocation.
func (i *Invocation) Stats() Stats { return i.stats }

// Tag returns the value of one of the task's tags, and false when the task has no such tag.
func (i *Invocation) Tag(key string) (string, bool) {
	v, ok := i.tags[key]
	return v, ok
}

// Tags returns a copy of the task's tags.
func (i *Invocation) Tags() map[string]string { return maps.Clone(i.tags) }

// Annotate records a key-value pair on this invocation; a later value for the same key replaces the earlier
// one. It is safe for concurrent use, so a task may call it from its own goroutines, but only until the task
// function returns: the invocation is then sealed and later annotations are ignored.
func (i *Invocation) Annotate(key, value string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.sealed {
		i.logger.LogAttrs(context.Background(), slog.LevelDebug, "Annotation ignored: the invocation has ended", slog.String("task", i.taskID), slog.String("key", key))
		return
	}
	if i.annotations == nil {
		i.annotations = make(map[string]string)
	}
	i.annotations[key] = value
}

// seal ends the invocation for writing and hands its annotations to the caller.
func (i *Invocation) seal() map[string]string {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.sealed = true
	a := i.annotations
	i.annotations = nil
	return a
}

// newInvocation describes the unit's due run, started (or skipped) at the given time. The invocation is
// built from the unit's state at that moment, before scheduling overwrites it.
func (s *Scheduler) newInvocation(su *schedulingUnit, started time.Time) *Invocation {
	m := su.meta
	return &Invocation{
		taskID:   su.ID(),
		id:       su.invocationID,
		attempt:  su.attempt,
		manual:   su.manual,
		window:   Window{Start: m.TriggerWindowStart, End: m.TriggerWindowEnd},
		expected: m.ExpectedTriggerTime,
		started:  started,
		tags:     su.options.Tags,
		stats: Stats{
			Count:       m.Count,
			Succeeded:   m.Succeeded,
			Failed:      m.Failed,
			LastRun:     timeOrZero(m.LastRun),
			LastSuccess: timeOrZero(m.LastSuccess),
			LastFailure: timeOrZero(m.LastFailure),
			LastError:   m.LastError,
		},
		logger: s.logger,
	}
}
