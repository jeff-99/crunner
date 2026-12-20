package crunner_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

func TestTaskStatusNames(t *testing.T) {
	for status, name := range map[s.TaskStatus]string{
		s.StatusIdle: "idle", s.StatusWaiting: "waiting", s.StatusQueued: "queued",
		s.StatusRunning: "running", s.StatusSuspended: "suspended", s.StatusStalled: "stalled",
	} {
		assert.Equal(t, name, status.String())
	}
	assert.Equal(t, "TaskStatus(42)", s.TaskStatus(42).String())
	assert.Equal(t, s.StatusIdle, s.TaskInfo{}.Status, "the zero value is idle")
}

func TestStatusIdleBeforeStartAndWaitingAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := s.New()
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusIdle, info.Status, "registered on a scheduler that has not been started")

		assert.NoError(t, sch.Start(t.Context()))
		time.Sleep(time.Second)
		synctest.Wait()
		info, _ = sch.Task("t")
		assert.Equal(t, s.StatusWaiting, info.Status)
		assert.False(t, info.NextRunTime.IsZero())
		assert.NoError(t, info.Problem)

		assert.NoError(t, sch.Stop(context.Background()))
		info, _ = sch.Task("t")
		assert.Equal(t, s.StatusIdle, info.Status, "a stopped scheduler schedules nothing")
	})
}

func TestStatusRunningAndQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t, s.WithMaxConcurrentRuns(1))
		long := func(ctx context.Context, inv *s.Invocation) error { time.Sleep(30 * time.Second); return nil }
		mustRegister(t, sch, long, every(10*time.Second), s.WithID("first"), s.WithPriority(5), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, long, every(10*time.Second), s.WithID("second"), s.WithMaxDrift(time.Hour))
		time.Sleep(12 * time.Second)
		synctest.Wait()

		first, _ := sch.Task("first")
		second, _ := sch.Task("second")
		assert.Equal(t, s.StatusRunning, first.Status)
		assert.Equal(t, s.StatusQueued, second.Status)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestStatusWaitingWhileARetryIsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t)
		mustRegister(t, sch, func(context.Context, *s.Invocation) error { return errors.New("boom") }, every(10*time.Second),
			s.WithID("retrying"), s.WithMaxDrift(10*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 2, InitialDelay: 4 * time.Second}))
		time.Sleep(12 * time.Second) // the first attempt failed at 10s, the retry is due at 14s
		synctest.Wait()

		info, _ := sch.Task("retrying")
		assert.Equal(t, s.StatusWaiting, info.Status)
		assert.False(t, info.NextRunTime.IsZero(), "the retry's due time")
		assert.NoError(t, info.Problem)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

type erroringSchedule struct{ err error }

func (f erroringSchedule) Next(context.Context, time.Time, *time.Time) (time.Time, error) {
	return time.Time{}, f.err
}

func TestStatusStalledOnAScheduleError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduleErr := errors.New("schedule broke")
		sch := start(t)
		mustRegister(t, sch, okTask(newWindowLog()), erroringSchedule{err: scheduleErr}, s.WithID("broken"))
		time.Sleep(time.Second)
		synctest.Wait()

		info, _ := sch.Task("broken")
		assert.Equal(t, s.StatusStalled, info.Status)
		assert.ErrorIs(t, info.Problem, scheduleErr)
		assert.True(t, info.NextRunTime.IsZero())

		assert.NoError(t, sch.Stop(context.Background()))
		info, _ = sch.Task("broken")
		assert.Equal(t, s.StatusIdle, info.Status, "no task is stalled on a stopped scheduler")
		assert.NoError(t, info.Problem)
	})
}

func TestStatusStalledOnAStateLoadErrorAndRecovered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		storeErr := errors.New("store down")
		store := newTestStore()
		store.set(func() { store.loadErr = storeErr })
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(2 * time.Second)
		synctest.Wait()

		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusStalled, info.Status)
		assert.ErrorIs(t, info.Problem, storeErr)

		store.set(func() { store.loadErr = nil })
		time.Sleep(10 * time.Second)
		synctest.Wait()
		info, _ = sch.Task("t")
		assert.Equal(t, s.StatusWaiting, info.Status, "the problem clears once the task is scheduled")
		assert.NoError(t, info.Problem)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
