package crunner_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	s "github.com/jeff-99/crunner"
)

type attemptRun struct {
	id             string
	attempt        int
	start, end, at time.Duration
	count, ok, bad int
}

type attemptLog struct {
	t0 time.Time
	mu sync.Mutex
	rs []attemptRun
}

func newAttemptLog() *attemptLog { return &attemptLog{t0: time.Now()} }

func (l *attemptLog) add(inv *s.Invocation) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := inv.Stats()
	l.rs = append(l.rs, attemptRun{
		id: inv.ID(), attempt: inv.Attempt(),
		start: inv.Window().Start.Sub(l.t0), end: inv.Window().End.Sub(l.t0), at: time.Since(l.t0),
		count: st.Count, ok: st.Succeeded, bad: st.Failed,
	})
}

func (l *attemptLog) runs() []attemptRun {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]attemptRun(nil), l.rs...)
}

func (l *attemptLog) ats() []time.Duration {
	var out []time.Duration
	for _, r := range l.runs() {
		out = append(out, r.at)
	}
	return out
}

// failTimes fails the first n attempts (all attempts when n < 0) with err, logging each attempt.
func failTimes(l *attemptLog, n int, err error) s.Task {
	var mu sync.Mutex
	calls := 0
	return func(ctx context.Context, inv *s.Invocation) error {
		l.add(inv)
		mu.Lock()
		calls++
		c := calls
		mu.Unlock()
		if n < 0 || c <= n {
			return err
		}
		return nil
	}
}

type outcomes struct {
	mu      sync.Mutex
	errs    []error
	success int
}

func (o *outcomes) opts() []s.SchedulingOption {
	return []s.SchedulingOption{
		s.WithErrorCallback(func(_ context.Context, _ s.InvocationInfo, err error) {
			o.mu.Lock()
			defer o.mu.Unlock()
			o.errs = append(o.errs, err)
		}),
		s.WithSuccessCallback(func(context.Context, s.InvocationInfo) {
			o.mu.Lock()
			defer o.mu.Unlock()
			o.success++
		}),
	}
}

func (o *outcomes) get() (errs []error, success int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]error(nil), o.errs...), o.success
}

var boom = errors.New("boom")

func TestRetryKeepsTheWindowAndInvocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		var o outcomes
		sch := start(t)
		mustRegister(t, sch, failTimes(l, 2, boom), every(10*time.Second), s.WithID("t"),
			s.WithRetry(s.RetryPolicy{MaxRetries: 3, InitialDelay: time.Second}),
			o.opts()[0], o.opts()[1], s.WithMaxDrift(5*time.Second))

		time.Sleep(15 * time.Second)
		synctest.Wait()
		rs := l.runs()
		require.Len(t, rs, 3)
		assert.Equal(t, []time.Duration{sec(10), sec(11), sec(13)}, l.ats())
		for i, r := range rs {
			assert.Equal(t, i+1, r.attempt)
			assert.Equal(t, rs[0].id, r.id)
			assert.NotEmpty(t, r.id)
			assert.Equal(t, sec(0), r.start)
			assert.Equal(t, sec(10), r.end)
			assert.Equal(t, 0, r.count, "statistics frozen")
		}
		errs, success := o.get()
		assert.Empty(t, errs, "retried attempts do not call back")
		assert.Equal(t, 1, success)
		info, _ := sch.Task("t")
		assert.Equal(t, 1, info.Count)
		assert.Equal(t, 1, info.SuccessfulCount)
		assert.Equal(t, 0, info.ErrorCount)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestNextWindowIsANewInvocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		sch := start(t)
		mustRegister(t, sch, failTimes(l, 1, boom), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 1, InitialDelay: time.Second}))
		time.Sleep(21 * time.Second)
		synctest.Wait()
		rs := l.runs()
		require.Len(t, rs, 3)
		assert.NotEqual(t, rs[0].id, rs[2].id)
		assert.Equal(t, 1, rs[2].attempt)
		assert.Equal(t, sec(10), rs[2].start)
		assert.Equal(t, 1, rs[2].count)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestErrorCallbackAfterTheLastAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		var o outcomes
		sch := start(t)
		mustRegister(t, sch, failTimes(l, -1, boom), every(100*time.Second), s.WithID("t"), s.WithMaxDrift(50*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 2, InitialDelay: time.Second}), o.opts()[0], o.opts()[1])
		time.Sleep(110 * time.Second)
		synctest.Wait()
		assert.Equal(t, []time.Duration{sec(100), sec(101), sec(103)}, l.ats())
		errs, success := o.get()
		assert.Equal(t, []error{boom}, errs)
		assert.Equal(t, 0, success)
		info, _ := sch.Task("t")
		assert.Equal(t, 1, info.ErrorCount)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetryBeyondMaxDriftIsNotScheduled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		var skips skipRecord
		sch := start(t)
		mustRegister(t, sch, failTimes(l, -1, boom), every(time.Hour), s.WithID("t"), s.WithMaxDrift(10*time.Minute), skips.cb(),
			s.WithRetry(s.RetryPolicy{MaxRetries: 5, InitialDelay: 4 * time.Minute}))
		time.Sleep(2*time.Hour + time.Minute)
		synctest.Wait()
		rs := l.runs()
		require.GreaterOrEqual(t, len(rs), 3)
		assert.Equal(t, []time.Duration{time.Hour, time.Hour + 4*time.Minute}, l.ats()[:2], "the retry due at +12m is too late")
		assert.Equal(t, time.Duration(0), rs[2].start, "window merged forward")
		assert.Equal(t, 2*time.Hour, rs[2].end)
		assert.Equal(t, 1, rs[2].attempt)
		assert.Empty(t, skips.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetryDoesNotPassTheNextTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		sch := start(t)
		mustRegister(t, sch, failTimes(l, -1, boom), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(time.Minute),
			s.WithRetry(s.RetryPolicy{MaxRetries: 3, InitialDelay: 4 * time.Second}))
		time.Sleep(21 * time.Second)
		synctest.Wait()
		rs := l.runs()
		require.GreaterOrEqual(t, len(rs), 3)
		assert.Equal(t, []time.Duration{sec(10), sec(14), sec(20)}, l.ats()[:3])
		assert.Equal(t, sec(0), rs[2].start)
		assert.Equal(t, sec(20), rs[2].end)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetryDroppedInTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		var o outcomes
		var skips skipRecord
		sch := start(t, s.WithMaxConcurrentRuns(1))
		mustRegister(t, sch, failTimes(l, -1, boom), every(time.Hour), s.WithID("retrier"), s.WithMaxDrift(2*time.Minute), skips.cb(),
			s.WithRetry(s.RetryPolicy{MaxRetries: 1, InitialDelay: time.Minute}), o.opts()[0])
		// Holds the only slot from 1h+30s until 1h+3m.
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if inv.Window().End.Sub(l.t0) == time.Hour+30*time.Second {
				time.Sleep(150 * time.Second)
			}
			return nil
		}, every(time.Hour+30*time.Second), s.WithID("blocker"), s.WithMaxDrift(time.Hour))

		time.Sleep(time.Hour + 4*time.Minute)
		synctest.Wait()
		assert.Equal(t, []time.Duration{time.Hour}, l.ats(), "the retry was not executed")
		errs, _ := o.get()
		assert.Equal(t, []error{boom}, errs)
		assert.Empty(t, skips.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBackfillRetriesThenReruns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		sch := start(t)
		mustRegister(t, sch, failTimes(l, -1, boom), every(10*time.Second), s.WithID("bf"), s.WithMaxDrift(time.Second),
			s.WithBackfill(), s.WithNotBefore(l.t0.Add(-80*time.Second)),
			s.WithRetry(s.RetryPolicy{MaxRetries: 2, InitialDelay: 500 * time.Millisecond}), s.WithMaxDrift(time.Second))
		time.Sleep(4 * time.Second)
		synctest.Wait()
		rs := l.runs()
		require.GreaterOrEqual(t, len(rs), 4)
		assert.Equal(t, []int{1, 2, 3, 1}, []int{rs[0].attempt, rs[1].attempt, rs[2].attempt, rs[3].attempt})
		assert.Equal(t, rs[0].id, rs[2].id)
		assert.NotEqual(t, rs[0].id, rs[3].id)
		assert.Equal(t, rs[0].start, rs[3].start)
		assert.Equal(t, []time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond, 2 * time.Second}, l.ats()[:4])
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetryableOutcomes(t *testing.T) {
	t.Run("panic", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newAttemptLog()
			var o outcomes
			sch := start(t)
			mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
				l.add(inv)
				if inv.Attempt() == 1 {
					panic("boom")
				}
				return nil
			}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
				s.WithRetry(s.RetryPolicy{MaxRetries: 1, InitialDelay: time.Second}), o.opts()[0], o.opts()[1])
			time.Sleep(12 * time.Second)
			synctest.Wait()
			assert.Equal(t, []time.Duration{sec(10), sec(11)}, l.ats())
			errs, success := o.get()
			assert.Empty(t, errs)
			assert.Equal(t, 1, success)
			assert.NoError(t, sch.Stop(context.Background()))
		})
	})
	t.Run("timeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newAttemptLog()
			sch := start(t)
			mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
				l.add(inv)
				if inv.Attempt() == 1 {
					<-ctx.Done()
					return ctx.Err()
				}
				return nil
			}, every(100*time.Second), s.WithID("t"), s.WithMaxDrift(50*time.Second), s.WithTimeout(2*time.Second),
				s.WithRetry(s.RetryPolicy{MaxRetries: 1, InitialDelay: time.Second}))
			time.Sleep(110 * time.Second)
			synctest.Wait()
			assert.Equal(t, []time.Duration{sec(100), sec(103)}, l.ats())
			assert.NoError(t, sch.Stop(context.Background()))
		})
	})
	t.Run("permanent", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newAttemptLog()
			var o outcomes
			sch := start(t)
			mustRegister(t, sch, failTimes(l, -1, s.Permanent(sql.ErrNoRows)), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
				s.WithRetry(s.RetryPolicy{MaxRetries: 3, InitialDelay: time.Second}), o.opts()[0])
			time.Sleep(12 * time.Second)
			synctest.Wait()
			assert.Equal(t, []time.Duration{sec(10)}, l.ats())
			errs, _ := o.get()
			require.Len(t, errs, 1)
			assert.ErrorIs(t, errs[0], sql.ErrNoRows)
			assert.NoError(t, sch.Stop(context.Background()))
		})
	})
	t.Run("stop is not retried", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			l := newAttemptLog()
			sch := start(t)
			mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
				l.add(inv)
				<-ctx.Done()
				return ctx.Err()
			}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
				s.WithRetry(s.RetryPolicy{MaxRetries: 3, InitialDelay: time.Second}))
			time.Sleep(11 * time.Second)
			synctest.Wait()
			assert.NoError(t, sch.Stop(context.Background()))
			time.Sleep(10 * time.Second)
			synctest.Wait()
			assert.Len(t, l.runs(), 1)
		})
	})
}

func TestStopDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		l := newAttemptLog()
		a := start(t, s.WithStateStore(store))
		task := failTimes(l, -1, boom)
		opts := []s.SchedulingOption{s.WithID("t"), s.WithMaxDrift(30 * time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 2, InitialDelay: 5 * time.Second})}
		mustRegister(t, a, task, every(10*time.Second), opts...)
		time.Sleep(12 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))
		time.Sleep(10 * time.Second)
		synctest.Wait()
		assert.Len(t, l.runs(), 1, "the pending retry never runs")
		recs, _ := store.snapshot()
		require.Len(t, recs, 1)
		assert.Equal(t, s.Failed, recs[0].Outcome)
		assert.Equal(t, 1, recs[0].Attempt)

		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, task, every(10*time.Second), opts...)
		time.Sleep(time.Second)
		synctest.Wait()
		rs := l.runs()
		require.Len(t, rs, 2)
		assert.Equal(t, 1, rs[1].attempt)
		assert.NotEqual(t, rs[0].id, rs[1].id)
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestRemovedDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		var removed sync.WaitGroup
		removed.Add(1)
		sch := start(t)
		mustRegister(t, sch, failTimes(l, -1, boom), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(30*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 2, InitialDelay: 5 * time.Second}),
			s.WithRemovedCallback(func(context.Context) { removed.Done() }))
		time.Sleep(12 * time.Second)
		synctest.Wait()
		require.NoError(t, sch.RemoveTask(context.Background(), "t"))
		time.Sleep(20 * time.Second)
		synctest.Wait()
		removed.Wait()
		assert.Len(t, l.runs(), 1)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestEveryAttemptIsRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		l := newAttemptLog()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, failTimes(l, 1, boom), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 1, InitialDelay: time.Second}))
		time.Sleep(12 * time.Second)
		synctest.Wait()
		recs, states := store.snapshot()
		require.Len(t, recs, 2)
		assert.Equal(t, s.Failed, recs[0].Outcome)
		assert.Equal(t, s.Succeeded, recs[1].Outcome)
		assert.Equal(t, []int{1, 2}, []int{recs[0].Attempt, recs[1].Attempt})
		assert.NotEmpty(t, recs[0].InvocationID)
		assert.Equal(t, recs[0].InvocationID, recs[1].InvocationID)
		assert.Equal(t, 0, states[0].Count)
		assert.True(t, states[0].CoveredUntil.Before(l.t0.Add(sec(10))), "window still open after the failed attempt")
		assert.Equal(t, 1, states[1].Count)
		assert.Equal(t, l.t0.Add(sec(10)), states[1].CoveredUntil)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetriedAttemptsDoNotCountForSuspension(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newAttemptLog()
		sch := start(t, s.WithMaxConsecutiveFailures(2))
		mustRegister(t, sch, failTimes(l, -1, boom), every(100*time.Second), s.WithID("t"), s.WithMaxDrift(50*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 3, InitialDelay: time.Second}))
		time.Sleep(110 * time.Second)
		synctest.Wait()
		assert.Len(t, l.runs(), 4)
		info, _ := sch.Task("t")
		assert.False(t, info.Suspended)
		assert.Equal(t, 1, info.ErrorCount)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetryPolicyValidation(t *testing.T) {
	reg := func(drift time.Duration, p s.RetryPolicy) error {
		return s.New().RegisterTask(func(context.Context, *s.Invocation) error { return nil }, every(time.Minute),
			s.WithMaxDrift(drift), s.WithRetry(p))
	}
	assert.NoError(t, reg(30*time.Second, s.RetryPolicy{MaxRetries: 3, InitialDelay: 29 * time.Second}))
	for name, p := range map[string]s.RetryPolicy{
		"delay equals drift": {MaxRetries: 1, InitialDelay: 30 * time.Second},
		"no retries":         {InitialDelay: time.Second},
		"no delay":           {MaxRetries: 1},
		"multiplier":         {MaxRetries: 1, InitialDelay: time.Second, Multiplier: 0.5},
		"negative max":       {MaxRetries: 1, InitialDelay: time.Second, MaxDelay: -1},
	} {
		assert.ErrorIs(t, reg(30*time.Second, p), s.ErrInvalidOption, name)
	}
}
