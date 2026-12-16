package crunner_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

type completion struct {
	info   s.TaskInfo
	reason s.CompletionReason
}

type completions struct {
	mu    sync.Mutex
	items []completion
}

func (c *completions) cb() s.SchedulingOption {
	return s.WithCompletedCallback(func(ctx context.Context, info s.TaskInfo, reason s.CompletionReason) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.items = append(c.items, completion{info, reason})
	})
}

func (c *completions) get() []completion {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]completion(nil), c.items...)
}

func TestRejectedMaxRunsRegistrationKeepsRunningTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t)
		var runs atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error { runs.Add(1); return nil }, every(time.Second), s.WithID("a"))

		err := sch.RegisterTask(func(ctx context.Context, inv *s.Invocation) error { return nil }, every(time.Second), s.WithID("a"), s.WithMaxRuns(0))
		assert.ErrorIs(t, err, s.ErrInvalidOption)

		time.Sleep(3 * time.Second)
		synctest.Wait()
		assert.Equal(t, int32(3), runs.Load())
		assert.Len(t, sch.ScheduledTasks(), 1)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestNotAfterStopsIntervalTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var done completions
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"), s.WithNotAfter(w.t0.Add(35*time.Second)), done.cb())

		time.Sleep(60 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {sec(10), sec(20), sec(20)}, {sec(20), sec(30), sec(30)}}, w.runs())
		assert.Empty(t, sch.ScheduledTasks())
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedNotAfter, got[0].reason)
			assert.Equal(t, 3, got[0].info.Count)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestWindowEndingExactlyAtNotAfterRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"), s.WithNotAfter(w.t0.Add(30*time.Second)))

		time.Sleep(60 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 3)
		assert.Empty(t, sch.ScheduledTasks())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBackfillBoundedByNotAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var done completions
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("bf"), s.WithBackfill(),
			s.WithNotBefore(w.t0.Add(-100*time.Second)), s.WithNotAfter(w.t0.Add(-45*time.Second)), done.cb())

		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Len(t, runs, 5) {
			assert.Equal(t, windowRun{-sec(100), -sec(90), 0}, runs[0])
			assert.Equal(t, windowRun{-sec(60), -sec(50), 0}, runs[4])
		}
		assert.Empty(t, sch.ScheduledTasks())
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedNotAfter, got[0].reason)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestMergedWindowStraddlingNotAfterIsNotRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var skips skipRecord
		var done completions
		sch := start(t)
		var calls atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			w.add(inv)
			if calls.Add(1) == 1 {
				time.Sleep(25 * time.Second)
			}
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(2*time.Second), s.WithNotAfter(w.t0.Add(35*time.Second)), skips.cb(), done.cb())

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}}, w.runs(), "the window due at 20s is skipped at 35s and its merged window ends at 40s, after NotAfter")
		assert.Len(t, skips.get(), 1)
		assert.Empty(t, sch.ScheduledTasks())
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedNotAfter, got[0].reason)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestNotAfterAppliesToFirstWindowAfterRestore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		notAfter := s.WithNotAfter(w.t0.Add(50 * time.Second))
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, okTask(w), every(10*time.Second), s.WithID("t"), notAfter)
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))
		assert.Len(t, w.runs(), 2)

		time.Sleep(100 * time.Second)
		var done completions
		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("t"), notAfter, done.cb())
		synctest.Wait()
		assert.Len(t, w.runs(), 2)
		assert.Empty(t, b.ScheduledTasks())
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedNotAfter, got[0].reason)
		}
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestMaxRunsLimitsRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		store := newTestStore()
		var done completions
		var removed atomic.Int32
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(3), done.cb(),
			s.WithRemovedCallback(func(context.Context) { removed.Add(1) }))

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Len(t, w.runs(), 3)
		assert.Empty(t, sch.ScheduledTasks())
		_, ok := sch.Task("t")
		assert.False(t, ok)
		assert.Zero(t, removed.Load(), "the removed callback is not called on completion")
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, s.CompletedMaxRuns, got[0].reason)
			assert.Equal(t, "t", got[0].info.ID)
			assert.Equal(t, 3, got[0].info.Count)
		}

		store.mu.Lock()
		assert.Zero(t, store.deletes, "completion never deletes saved state")
		store.mu.Unlock()
		state, found, _ := store.mem.Load(context.Background(), "t")
		assert.True(t, found)
		assert.Equal(t, 3, state.Count)
		assert.Equal(t, w.t0.Add(30*time.Second), state.CoveredUntil)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSkippedRunsDoNotCountTowardMaxRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var skips skipRecord
		sch := start(t)
		var calls atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			w.add(inv)
			if calls.Add(1) == 1 {
				time.Sleep(25 * time.Second)
			}
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(2*time.Second), s.WithMaxRuns(2), skips.cb())

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Len(t, skips.get(), 1)
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {sec(10), sec(40), sec(40)}}, w.runs())
		assert.Empty(t, sch.ScheduledTasks())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailedRunsCountTowardMaxRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var done completions
		sch := start(t)
		mustRegister(t, sch, failNTimes(w, 1), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(2), done.cb())

		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Len(t, w.runs(), 2)
		assert.Empty(t, sch.ScheduledTasks())
		if got := done.get(); assert.Len(t, got, 1) {
			assert.Equal(t, 1, got[0].info.ErrorCount)
			assert.Equal(t, 2, got[0].info.Count)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestMaxRunsHoldsAcrossRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(5))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))
		assert.Len(t, w.runs(), 2)

		var done completions
		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(3), done.cb())
		time.Sleep(30 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Len(t, runs, 3, "exactly one more run") {
			assert.Equal(t, windowRun{sec(20), sec(30), sec(30)}, runs[2])
		}
		assert.Empty(t, b.ScheduledTasks())
		assert.Len(t, done.get(), 1)
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestCompletedTaskCompletesAgainWithoutRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		var done completions
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(3), done.cb())
		time.Sleep(40 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))
		assert.Len(t, w.runs(), 3)
		assert.Len(t, done.get(), 1)

		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(3), done.cb())
		time.Sleep(30 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 3, "no further run")
		assert.Empty(t, b.ScheduledTasks())
		if got := done.get(); assert.Len(t, got, 2) {
			assert.Equal(t, s.CompletedMaxRuns, got[1].reason)
			assert.Equal(t, 3, got[1].info.Count)
		}
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestRaisingMaxRunsContinuesFromSavedState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(3))
		time.Sleep(40 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))
		assert.Len(t, w.runs(), 3)

		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxRuns(5))
		time.Sleep(30 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Len(t, runs, 5) {
			assert.Equal(t, windowRun{sec(30), sec(40), sec(40)}, runs[3])
			assert.Equal(t, windowRun{sec(40), sec(50), sec(50)}, runs[4])
		}
		assert.Empty(t, b.ScheduledTasks())
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestReplacementRegisteredWhileRunningSurvivesCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var done completions
		sch := start(t)
		var replaced atomic.Bool
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if replaced.CompareAndSwap(false, true) {
				assert.NoError(t, sch.RegisterTask(func(context.Context, *s.Invocation) error { return nil }, every(time.Hour), s.WithID("t")))
			}
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxRuns(1), done.cb())

		time.Sleep(30 * time.Second)
		synctest.Wait()
		assert.Len(t, sch.ScheduledTasks(), 1, "the replacement stays registered")
		assert.Empty(t, done.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBlockingCompletedCallbackDoesNotStallOtherTasks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var other atomic.Int32
		sch := start(t)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error { return nil }, every(10*time.Second), s.WithID("limited"), s.WithMaxRuns(1),
			s.WithCompletedCallback(func(context.Context, s.TaskInfo, s.CompletionReason) { <-release }))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error { other.Add(1); return nil }, every(10*time.Second), s.WithID("other"))

		time.Sleep(35 * time.Second)
		synctest.Wait()
		assert.Equal(t, int32(3), other.Load())
		close(release)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestStopWaitsForCompletedCallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var returned atomic.Bool
		sch := start(t)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error { return nil }, every(10*time.Second), s.WithID("limited"), s.WithMaxRuns(1),
			s.WithCompletedCallback(func(context.Context, s.TaskInfo, s.CompletionReason) {
				<-release
				returned.Store(true)
			}))

		time.Sleep(15 * time.Second)
		synctest.Wait()
		stopped := make(chan struct{})
		go func() {
			assert.NoError(t, sch.Stop(context.Background()))
			close(stopped)
		}()
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("Stop returned while the completed callback was running")
		default:
		}
		close(release)
		<-stopped
		assert.True(t, returned.Load())
	})
}
