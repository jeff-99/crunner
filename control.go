package crunner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

var (
	// ErrNotRunning is returned by RunNow, Pause and Resume when the scheduler is not running.
	ErrNotRunning = errors.New("scheduler is not running")
	// ErrRunRejected is returned (wrapped) by RunNow when the task cannot be run now: a run of it is already
	// executing or queued, it is suspended, it reached its maximum number of runs, its NotAfter has passed, or
	// its saved state could not be loaded.
	ErrRunRejected = errors.New("run rejected")
)

type controlKind int

const (
	controlRunNow controlKind = iota
	controlPause
	controlResume
)

// controlRequest asks the main loop, which owns every task's scheduling state, to act on one task.
type controlRequest struct {
	kind  controlKind
	id    string
	reply chan error
	// run is the context of the run of the scheduler the caller saw. A request that reaches a later run, for example
	// after a stop and start, is not carried out: its caller has been told that the scheduler is not running.
	run context.Context
}

// RunNow starts an invocation of the registered task with the given ID immediately, outside its schedule.
//
// The invocation is a normal run: it goes through the ready queue, the concurrency limit and the task's
// priority, uses the task's retry policy, callbacks, telemetry and state store, and counts in its statistics,
// run limit and suspension. Invocation.Manual reports true for it. Its window is [covered-until, now): from the
// end of the task's last successful window to the time of the call, or an empty window at the time of the
// call when the task has no such point yet. When it succeeds the task's covered-until point moves to the end
// of that window, and the next scheduled window starts there. For a cron schedule that is still on its grid;
// for an interval schedule, whose points are the previous window end plus the interval, the grid continues from
// the manual run's end. When it fails the window stays open and is merged into the next one, which, for an
// interval schedule, ends one interval after the manual run's end.
//
// RunNow returns once the run is queued or started, not when it finishes; ctx bounds the wait for the
// scheduler. It returns ErrNotRunning when the scheduler is not running, an error wrapping ErrTaskNotFound for
// an unknown ID, and an error wrapping ErrRunRejected when the task already has a run executing or queued,
// is suspended, reached its maximum number of runs, or is past its NotAfter. A paused task can be run, and stays
// paused.
func (s *Scheduler) RunNow(ctx context.Context, id string) error {
	return s.control(ctx, controlRunNow, id)
}

// Pause stops a registered task from starting runs, without deleting its saved state. A run that is waiting in
// the ready queue is dropped without being executed and without calling any callback, and its window stays
// uncovered; a run that is executing finishes and is recorded, and the task is not scheduled afterwards. Pausing
// counts as neither a failure nor a skip. Pausing a paused task succeeds. The task reports the status
// StatusPaused, and the pause is not saved: a stop and start of the scheduler, and a replacement of the
// task, end it. ctx bounds the wait for the scheduler. It returns ErrNotRunning when the scheduler is not
// running and an error wrapping ErrTaskNotFound for an unknown ID.
func (s *Scheduler) Pause(ctx context.Context, id string) error {
	return s.control(ctx, controlPause, id)
}

// Resume schedules a paused task again from its covered-until point, as after downtime: the windows that passed
// while it was paused are merged into one, and the usual drift rules decide whether that run starts or is
// skipped and merged into the next. Resuming a task that is not paused succeeds and changes nothing. ctx
// bounds the wait for the scheduler. It returns ErrNotRunning when the scheduler is not running and an error
// wrapping ErrTaskNotFound for an unknown ID.
func (s *Scheduler) Resume(ctx context.Context, id string) error {
	return s.control(ctx, controlResume, id)
}

// control sends a request to the main loop and waits for its answer, the caller's context, or the end of the
// run of the scheduler.
func (s *Scheduler) control(ctx context.Context, kind controlKind, id string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx := s.currentCtx()
	if s.state.Load() != stateRunning || runCtx == nil {
		return ErrNotRunning
	}

	req := controlRequest{kind: kind, id: id, reply: make(chan error, 1), run: runCtx}
	select {
	case s.controlCh <- req:
	case <-ctx.Done():
		return ctx.Err()
	case <-runCtx.Done():
		return ErrNotRunning
	}
	select {
	case err := <-req.reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-runCtx.Done():
		return ErrNotRunning
	}
}

// handleControl runs on the main loop.
func (s *Scheduler) handleControl(req controlRequest) error {
	if req.run != s.currentCtx() {
		return ErrNotRunning
	}
	value, ok := s.tasks.Load(req.id)
	if !ok {
		return fmt.Errorf("task with id %s: %w", req.id, ErrTaskNotFound)
	}
	su := value.(*schedulingUnit)
	// A task that was registered a moment ago may not have been taken over by the loop yet; its own request is then
	// ignored as a duplicate.
	if s.owned[su.ID()] != su {
		s.adopt(su)
	}

	switch req.kind {
	case controlRunNow:
		return s.runNow(su)
	case controlPause:
		s.pause(su)
	case controlResume:
		s.resume(su)
	}
	return nil
}

func reject(reason string) error {
	return fmt.Errorf("%w: %s", ErrRunRejected, reason)
}

// runNow queues a manual invocation of the unit. It runs on the main loop.
func (s *Scheduler) runNow(su *schedulingUnit) error {
	if su.suspended {
		return reject("the task is suspended; register it again to resume it")
	}
	if su.running || su.queued {
		return reject("a run of the task is already executing or queued")
	}

	ctx, cancel := withOptionalTimeout(s.currentCtx(), s.scheduleTimeout)
	defer cancel()
	if !su.restored && !s.restore(ctx, su) {
		return reject("the task's saved state could not be loaded")
	}
	if s.maxRunsReached(su) {
		s.complete(su, CompletedMaxRuns)
		return reject("the task reached its maximum number of runs")
	}

	now := time.Now()
	if su.options.NotAfter != nil && now.After(*su.options.NotAfter) {
		return reject("the task's NotAfter has passed")
	}
	if su.coveredUntil.IsZero() {
		if su.options.Backfill && su.options.NotBefore != nil {
			su.coveredUntil = *su.options.NotBefore
		} else {
			su.coveredUntil = now
		}
	}
	start, end := su.coveredUntil, now
	if end.Before(start) {
		end = start
	}

	if su.timer != nil {
		su.timer.Stop()
	}
	su.meta.TriggerWindowStart = start
	su.meta.TriggerWindowEnd = end
	su.meta.ExpectedTriggerTime = now
	su.manual = true
	su.backfilling = false // a manual run is not a backfill run: a failed one merges forward like any other
	s.startInvocation(ctx, su)
	s.enqueue(su) // not late: its expected time is now. A paused task can be run, and stays paused.
	return nil
}

// pause stops scheduling the unit. It runs on the main loop.
func (s *Scheduler) pause(su *schedulingUnit) {
	if su.paused {
		return
	}
	su.paused = true
	if su.timer != nil {
		su.timer.Stop()
	}
	if su.queued {
		s.dequeue(su)
	}
	su.nextRun = time.Time{}
	s.trace("Task paused", slog.String("task", su.ID()))
	su.publish()
}

// resume schedules a paused unit again from its covered-until point. It runs on the main loop.
func (s *Scheduler) resume(su *schedulingUnit) {
	if !su.paused {
		return
	}
	su.paused = false
	s.trace("Task resumed", slog.String("task", su.ID()))
	if su.running || su.queued {
		// The result of the run in progress schedules the task.
		su.publish()
		return
	}
	s.scheduleTask(su)
}

// dequeue removes a unit's run from the ready queue without executing it.
func (s *Scheduler) dequeue(su *schedulingUnit) {
	for i, queued := range s.queue {
		if queued == su {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			break
		}
	}
	su.queued = false
}
