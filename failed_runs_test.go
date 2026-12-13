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

type windowRun struct {
	start, end time.Duration
	at         time.Duration
}

type windowLog struct {
	t0 time.Time
	mu sync.Mutex
	rs []windowRun
}

func newWindowLog() *windowLog { return &windowLog{t0: time.Now()} }

func (w *windowLog) add(m s.TriggerMetadata) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rs = append(w.rs, windowRun{
		start: m.TriggerWindowStart.Sub(w.t0),
		end:   m.TriggerWindowEnd.Sub(w.t0),
		at:    time.Since(w.t0),
	})
}

func (w *windowLog) runs() []windowRun {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]windowRun(nil), w.rs...)
}

func sec(n float64) time.Duration { return time.Duration(n * float64(time.Second)) }

// failFirst returns a task that fails its first n runs and records every run's window.
func failFirst(w *windowLog, n int, action func(ctx context.Context)) s.Task {
	var calls atomic.Int32
	return func(ctx context.Context, m s.TriggerMetadata) error {
		w.add(m)
		if int(calls.Add(1)) <= n {
			if action != nil {
				action(ctx)
			}
			return errors.New("boom")
		}
		return nil
	}
}

func TestFailedWindowsAreMergedAndClosedBySuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, failFirst(w, 2, nil), every(10*time.Second), s.WithID("t"))

		time.Sleep(45 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{
			{0, sec(10), sec(10)},
			{0, sec(20), sec(20)},
			{0, sec(30), sec(30)},
			{sec(30), sec(40), sec(40)},
		}, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestLongFailingRunIsNotLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, failFirst(w, 1, func(context.Context) { time.Sleep(25 * time.Second) }), every(10*time.Second), s.WithID("t"))

		time.Sleep(41 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{
			{0, sec(10), sec(10)},
			{0, sec(40), sec(40)},
		}, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPanickingRunLeavesWindowOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var first atomic.Bool
		sch := start(t)
		mustRegister(t, sch, func(ctx context.Context, m s.TriggerMetadata) error {
			w.add(m)
			if first.CompareAndSwap(false, true) {
				panic("boom")
			}
			return nil
		}, every(10*time.Second), s.WithID("t"))

		time.Sleep(21 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {0, sec(20), sec(20)}}, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailureDoesNotSkipOrBoost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var skips skipRecord
		sch := start(t)
		mustRegister(t, sch, failFirst(w, 3, nil), every(10*time.Second), s.WithID("t"), skips.cb())

		time.Sleep(45 * time.Second)
		synctest.Wait()
		assert.Empty(t, skips.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailureFollowedByDrift(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		r := newRecorder()
		var skips skipRecord
		sch := start(t, s.WithMaxConcurrentRuns(1))
		var gateRuns atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, m s.TriggerMetadata) error {
			if gateRuns.Add(1) == 1 {
				time.Sleep(12 * time.Second)
			}
			return nil
		}, every(15*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, failFirst(w, 1, nil), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second), skips.cb())

		time.Sleep(35 * time.Second)
		synctest.Wait()
		got := skips.get()
		if assert.Len(t, got, 1) {
			assert.Equal(t, r.t0, got[0].TriggerWindowStart)
			assert.Equal(t, r.t0.Add(20*time.Second), got[0].TriggerWindowEnd)
		}
		runs := w.runs()
		if assert.Len(t, runs, 2) {
			assert.Equal(t, windowRun{0, sec(10), sec(10)}, runs[0])
			assert.Equal(t, windowRun{0, sec(30), sec(30)}, runs[1])
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunCutOffByStopIsCoveredAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		var first atomic.Bool
		mustRegister(t, sch, func(ctx context.Context, m s.TriggerMetadata) error {
			w.add(m)
			if first.CompareAndSwap(false, true) {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}, every(10*time.Second), s.WithID("t"))

		time.Sleep(15 * time.Second)
		synctest.Wait()
		assert.NoError(t, sch.Stop(context.Background()))
		time.Sleep(10 * time.Second)
		assert.NoError(t, sch.Start(t.Context()))
		time.Sleep(time.Second)
		synctest.Wait()

		runs := w.runs()
		if assert.GreaterOrEqual(t, len(runs), 2) {
			assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {0, sec(10), sec(25)}}, runs[:2])
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailedBackfillWindowIsRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var skips skipRecord
		sch := start(t)
		mustRegister(t, sch, failFirst(w, 1, nil), every(10*time.Second), s.WithID("t"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-100*time.Second)), skips.cb())

		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.GreaterOrEqual(t, len(runs), 3) {
			assert.Equal(t, windowRun{sec(-100), sec(-90), 0}, runs[0])
			assert.Equal(t, windowRun{sec(-100), sec(-90), sec(0.5)}, runs[1])
			assert.Equal(t, windowRun{sec(-90), sec(-80), sec(0.5)}, runs[2])
		}
		assert.Empty(t, skips.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBackfillRetriesAreNotSkippedForDrift(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var skips skipRecord
		sch := start(t)
		mustRegister(t, sch, failFirst(w, 5, nil), every(10*time.Second), s.WithID("t"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-100*time.Second)), s.WithMaxDrift(time.Second), skips.cb())

		time.Sleep(3 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.GreaterOrEqual(t, len(runs), 6) {
			for i := 0; i < 6; i++ {
				assert.Equal(t, windowRun{sec(-100), sec(-90), time.Duration(i) * sec(0.5)}, runs[i])
			}
		}
		assert.Empty(t, skips.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
