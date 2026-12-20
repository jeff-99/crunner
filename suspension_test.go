package crunner_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

// failNTimes fails its first n runs, then succeeds, and records every run's window.
func failNTimes(w *windowLog, n int) s.Task { return failFirst(w, n, nil) }

type suspensions struct {
	mu   sync.Mutex
	ids  []string
	errs []error
	meta []invView
}

func (x *suspensions) cb() s.SuspendCallback {
	return func(ctx context.Context, inv s.InvocationInfo, err error) {
		x.mu.Lock()
		defer x.mu.Unlock()
		x.ids = append(x.ids, inv.TaskID())
		x.errs = append(x.errs, err)
		x.meta = append(x.meta, view(inv))
	}
}

func (x *suspensions) count() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return len(x.ids)
}

func TestSuccessResetsFailureCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var sus suspensions
		sch := start(t, s.WithSuspendCallback(sus.cb()))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			n := calls.Add(1)
			if n == 10 {
				return nil
			}
			if n <= 19 {
				return errors.New("boom")
			}
			return nil
		}, every(time.Second), s.WithID("t"))

		time.Sleep(21 * time.Second)
		synctest.Wait()
		assert.Zero(t, sus.count(), "9 failures, a success, then 9 failures never reach the limit")
		info, _ := sch.Task("t")
		assert.NotEqual(t, s.StatusSuspended, info.Status)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSkipsDoNotCountTowardSuspension(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var sus suspensions
		var skips skipRecord
		sch := start(t, s.WithMaxConcurrentRuns(1), s.WithMaxConsecutiveFailures(3), s.WithSuspendCallback(sus.cb()))
		// The gate holds the only slot from 25s to 45s, so the task's run due at 30s is skipped at 45s.
		var gate atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if gate.Add(1) == 1 {
				time.Sleep(20 * time.Second)
			}
			return nil
		}, every(25*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, failFirst(w, 100, nil), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(2*time.Second), skips.cb())

		time.Sleep(46 * time.Second)
		synctest.Wait()
		assert.Len(t, skips.get(), 1)
		info, _ := sch.Task("t")
		assert.NotEqual(t, s.StatusSuspended, info.Status, "two failures and a skip are not three failures")

		time.Sleep(10 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {0, sec(20), sec(20)}, {0, sec(50), sec(50)}}, w.runs())
		assert.Equal(t, 1, sus.count())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestZeroLimitNeverSuspends(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var sus suspensions
		sch := start(t, s.WithMaxConsecutiveFailures(0), s.WithSuspendCallback(sus.cb()))
		mustRegister(t, sch, failNTimes(w, 1000), every(time.Second), s.WithID("t"))
		time.Sleep(100*time.Second + 500*time.Millisecond)
		synctest.Wait()
		assert.Zero(t, sus.count())
		assert.Len(t, w.runs(), 100)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestCaughtUpTaskIsSuspended(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var sus suspensions
		sch := start(t, s.WithMaxConsecutiveFailures(3), s.WithSuspendCallback(sus.cb()))
		mustRegister(t, sch, failNTimes(w, 1000), every(10*time.Second), s.WithID("t"))

		time.Sleep(60 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {0, sec(20), sec(20)}, {0, sec(30), sec(30)}}, w.runs())
		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusSuspended, info.Status)
		assert.Equal(t, 3, info.Failed)
		assert.EqualError(t, info.LastError, "boom")
		assert.True(t, info.NextRunTime.IsZero())
		assert.NotEqual(t, s.StatusRunning, info.Status)

		if assert.Equal(t, 1, sus.count()) {
			assert.Equal(t, "t", sus.ids[0])
			assert.EqualError(t, sus.errs[0], "boom")
			assert.Equal(t, w.t0, sus.meta[0].Window.Start)
			assert.Equal(t, w.t0.Add(30*time.Second), sus.meta[0].Window.End)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestStuckBackfillIsSuspendedAfterDefaultLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var sus suspensions
		sch := start(t, s.WithSuspendCallback(sus.cb()))
		mustRegister(t, sch, failNTimes(w, 1000), every(10*time.Second), s.WithID("bf"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-100*time.Second)))

		time.Sleep(10 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Len(t, runs, 10) {
			assert.Equal(t, sec(4.5), runs[9].at)
			for _, r := range runs {
				assert.Equal(t, sec(-100), r.start)
			}
		}
		assert.Equal(t, 1, sus.count())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSuspendedTaskStaysSuspendedAcrossStopAndStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t, s.WithMaxConsecutiveFailures(1))
		mustRegister(t, sch, failNTimes(w, 1000), every(10*time.Second), s.WithID("t"))
		time.Sleep(15 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 1)

		assert.NoError(t, sch.Stop(context.Background()))
		assert.NoError(t, sch.Start(t.Context()))
		time.Sleep(60 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 1)
		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusSuspended, info.Status)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRemoveSuspendedTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var removed atomic.Int32
		sch := start(t, s.WithMaxConsecutiveFailures(1))
		mustRegister(t, sch, failNTimes(newWindowLog(), 10), every(10*time.Second), s.WithID("t"),
			s.WithRemovedCallback(func(ctx context.Context) { removed.Add(1) }))
		time.Sleep(15 * time.Second)
		synctest.Wait()

		assert.NoError(t, sch.RemoveTask(context.Background(), "t"))
		synctest.Wait()
		_, found := sch.Task("t")
		assert.False(t, found)
		assert.Equal(t, int32(1), removed.Load())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSuspendCallbackDoesNotBlockAndStopWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var entered atomic.Bool
		w := newWindowLog()
		sch := start(t, s.WithMaxConsecutiveFailures(1), s.WithSuspendCallback(func(ctx context.Context, inv s.InvocationInfo, err error) {
			entered.Store(true)
			<-release
		}))
		mustRegister(t, sch, failNTimes(newWindowLog(), 10), every(10*time.Second), s.WithID("bad"))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("good"))

		time.Sleep(35 * time.Second)
		synctest.Wait()
		assert.True(t, entered.Load())
		assert.Len(t, w.runs(), 3, "other tasks keep running while the callback blocks")

		stopped := make(chan error, 1)
		go func() { stopped <- sch.Stop(context.Background()) }()
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("Stop returned before the suspend callback returned")
		default:
		}
		close(release)
		assert.NoError(t, <-stopped)
	})
}

func TestResumeSuspendedBackfillByRegistration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t, s.WithMaxConsecutiveFailures(3))
		bf := []s.SchedulingOption{s.WithID("bf"), s.WithBackfill(), s.WithNotBefore(w.t0.Add(-100 * time.Second))}
		mustRegister(t, sch, failNTimes(w, 1000), every(10*time.Second), bf...)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		info, _ := sch.Task("bf")
		assert.Equal(t, s.StatusSuspended, info.Status)
		before := len(w.runs())

		mustRegister(t, sch, okTask(w), every(10*time.Second), bf...)
		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Greater(t, len(runs), before) {
			assert.Equal(t, sec(-100), runs[before].start)
			assert.Equal(t, sec(-90), runs[before].end)
		}
		info, _ = sch.Task("bf")
		assert.NotEqual(t, s.StatusSuspended, info.Status)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestResumeSuspendedCaughtUpTaskByRegistration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t, s.WithMaxConsecutiveFailures(3))
		mustRegister(t, sch, failNTimes(w, 1000), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		info, _ := sch.Task("t")
		assert.NotEqual(t, s.StatusSuspended, info.Status)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		info, _ = sch.Task("t")
		assert.Equal(t, s.StatusSuspended, info.Status)

		// Registered again at 35s: the first window covers the failed span from the start.
		before := len(w.runs())
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Greater(t, len(runs), before) {
			assert.Equal(t, windowRun{0, sec(10), sec(35)}, runs[before])
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRestartResumesSuspendedTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store), s.WithMaxConsecutiveFailures(1))
		mustRegister(t, a, failNTimes(w, 1000), every(10*time.Second), s.WithID("t"))
		time.Sleep(12 * time.Second)
		synctest.Wait()
		info, _ := a.Task("t")
		assert.Equal(t, s.StatusSuspended, info.Status)
		assert.NoError(t, a.Stop(context.Background()))

		b := start(t, s.WithStateStore(store), s.WithMaxConsecutiveFailures(1))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(time.Second)
		synctest.Wait()
		info, _ = b.Task("t")
		assert.NotEqual(t, s.StatusSuspended, info.Status)
		assert.Len(t, w.runs(), 2)
		assert.NoError(t, b.Stop(context.Background()))
	})
}
