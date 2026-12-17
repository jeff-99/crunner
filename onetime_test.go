package crunner_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

func TestOneTimeTaskRunsOnceAndCompletes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		var done completions
		removed := 0
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), s.At(w.t0.Add(10*time.Second)), s.WithID("once"), done.cb(),
			s.WithRemovedCallback(func(context.Context) { removed++ }))

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}}, w.runs())
		assert.Empty(t, sch.ScheduledTasks())
		assert.Zero(t, removed)
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedScheduleExhausted, got[0].reason)
			assert.Equal(t, 1, got[0].info.Count)
		}
		store.mu.Lock()
		assert.Zero(t, store.deletes)
		store.mu.Unlock()
		state, found, _ := store.mem.Load(context.Background(), "once")
		assert.True(t, found)
		assert.Equal(t, w.t0.Add(10*time.Second), state.CoveredUntil)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestOneTimeTaskWithBackfillWindowStartsAtNotBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), s.At(w.t0.Add(10*time.Second)), s.WithID("once"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-20*time.Second)))

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []windowRun{{-sec(20), sec(10), sec(10)}}, w.runs())
		assert.Empty(t, sch.ScheduledTasks())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPastOneTimeWithinDriftRunsWithEmptyWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), s.At(w.t0.Add(-5*time.Second)), s.WithID("once"))

		synctest.Wait()
		assert.Equal(t, []windowRun{{-sec(5), -sec(5), 0}}, w.runs())
		assert.Empty(t, sch.ScheduledTasks())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPastOneTimeWithBackfillGetsRealWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), s.At(w.t0.Add(-5*time.Second)), s.WithID("once"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-20*time.Second)))

		synctest.Wait()
		assert.Equal(t, []windowRun{{-sec(20), -sec(5), 0}}, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPastOneTimeBeyondDriftIsSkippedThenCompletes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		var skips skipRecord
		var done completions
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), s.At(w.t0.Add(-time.Hour)), s.WithID("once"), skips.cb(), done.cb())

		synctest.Wait()
		assert.Empty(t, w.runs())
		assert.Len(t, skips.get(), 1)
		assert.Empty(t, sch.ScheduledTasks())
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedScheduleExhausted, got[0].reason)
		}
		recs, states := store.snapshot()
		if assert.Len(t, recs, 1) {
			assert.Equal(t, s.OutcomeSkipped, recs[0].Outcome)
			assert.Equal(t, w.t0, states[0].CoveredUntil, "the skip does not move the covered-until point")
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailedOneTimeRunIsRecordedAndNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		var done completions
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, failTask(w), s.At(w.t0.Add(10*time.Second)), s.WithID("once"), done.cb())

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Len(t, w.runs(), 1)
		assert.Empty(t, sch.ScheduledTasks())
		assert.Len(t, done.get(), 1)
		state, found, _ := store.mem.Load(context.Background(), "once")
		assert.True(t, found)
		assert.Equal(t, 1, state.Failed)
		assert.Equal(t, "boom", state.LastError)
		assert.Equal(t, w.t0, state.CoveredUntil, "a failed run does not cover its window")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

type brokenSchedule struct{ err error }

func (b brokenSchedule) Next(context.Context, time.Time, *time.Time) (time.Time, error) {
	return time.Time{}, b.err
}

func TestScheduleErrorsOtherThanNoMoreRunsKeepTaskRegistered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs lockedBuffer
		w := newWindowLog()
		var done completions
		sch := start(t, s.WithLogger(slog.New(slog.NewJSONHandler(&logs, nil))))
		mustRegister(t, sch, okTask(w), brokenSchedule{errors.New("nope")}, s.WithID("broken"), done.cb())

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Empty(t, w.runs())
		assert.Len(t, sch.ScheduledTasks(), 1)
		assert.Empty(t, done.get())
		assert.Contains(t, logs.String(), "Failed to get next run time from schedule")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestCustomScheduleReturningNoMoreRunsCompletesQuietly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs lockedBuffer
		w := newWindowLog()
		var done completions
		sch := start(t, s.WithLogger(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo}))))
		mustRegister(t, sch, okTask(w), brokenSchedule{fmt.Errorf("wrapped: %w", s.ErrNoMoreRuns)}, s.WithID("custom"), done.cb())

		synctest.Wait()
		assert.Empty(t, sch.ScheduledTasks())
		assert.NotContains(t, logs.String(), `"level":"ERROR"`)
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedScheduleExhausted, got[0].reason)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestCoveredOneTimeTaskCompletesAgainAfterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		at := w.t0.Add(10 * time.Second)
		var done completions
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, okTask(w), s.At(at), s.WithID("once"), done.cb())
		time.Sleep(15 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))
		assert.Len(t, w.runs(), 1)

		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), s.At(at), s.WithID("once"), done.cb())
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Len(t, w.runs(), 1, "no further run")
		assert.Empty(t, b.ScheduledTasks())
		assert.Len(t, done.get(), 2)
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestUncoveredOneTimeTaskRunsAgainAfterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		at := w.t0.Add(10 * time.Second)
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, failTask(w), s.At(at), s.WithID("once"))
		time.Sleep(15 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))

		time.Sleep(5 * time.Second)
		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), s.At(at), s.WithID("once"))
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {0, sec(10), sec(20)}}, w.runs())
		assert.Empty(t, b.ScheduledTasks())
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestSameIDWithLaterTimeRunsFromEarlierTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, okTask(w), s.At(w.t0.Add(10*time.Second)), s.WithID("once"))
		time.Sleep(15 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))

		time.Sleep(5 * time.Second)
		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), s.At(w.t0.Add(30*time.Second)), s.WithID("once"))
		time.Sleep(20 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {sec(10), sec(30), sec(30)}}, w.runs())
		assert.Empty(t, b.ScheduledTasks())
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestIDReusableAfterOneTimeCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		removed := 0
		sch := start(t)
		mustRegister(t, sch, okTask(w), s.At(w.t0.Add(10*time.Second)), s.WithID("x"),
			s.WithRemovedCallback(func(context.Context) { removed++ }))
		time.Sleep(15 * time.Second)
		synctest.Wait()
		assert.Empty(t, sch.ScheduledTasks())

		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("x"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.Len(t, sch.ScheduledTasks(), 1)
		runs := w.runs()
		if assert.Len(t, runs, 4, "the new task resumes from the saved state: its first window starts where the one-time one ended") {
			assert.Equal(t, windowRun{sec(10), sec(20), sec(20)}, runs[1])
		}
		assert.Zero(t, removed)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
