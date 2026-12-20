package crunner_test

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	s "github.com/jeff-99/crunner"
)

func TestControlMethodsNeedARunningScheduler(t *testing.T) {
	sch := s.New()
	mustRegister(t, sch, okTask(newWindowLog()), every(time.Minute), s.WithID("t"))
	ctx := context.Background()

	assert.ErrorIs(t, sch.RunNow(ctx, "t"), s.ErrNotRunning)
	assert.ErrorIs(t, sch.Pause(ctx, "t"), s.ErrNotRunning)
	assert.ErrorIs(t, sch.Resume(ctx, "t"), s.ErrNotRunning)
}

func TestControlMethodsRejectAnUnknownTask(t *testing.T) {
	sch := start(t)
	ctx := context.Background()

	assert.ErrorIs(t, sch.RunNow(ctx, "nobody"), s.ErrTaskNotFound)
	assert.ErrorIs(t, sch.Pause(ctx, "nobody"), s.ErrTaskNotFound)
	assert.ErrorIs(t, sch.Resume(ctx, "nobody"), s.ErrTaskNotFound)
	assert.NoError(t, sch.Stop(ctx))
	assert.ErrorIs(t, sch.RunNow(ctx, "nobody"), s.ErrNotRunning, "after a stop")
}

func TestRunNowStartsARunOutsideTheSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		var manual []bool
		var mu sync.Mutex
		sch := start(t)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			w.add(inv)
			mu.Lock()
			manual = append(manual, inv.Manual())
			mu.Unlock()
			return nil
		}, every(10*time.Second), s.WithID("t"))

		time.Sleep(3 * time.Second)
		require.NoError(t, sch.RunNow(context.Background(), "t"))
		synctest.Wait()

		runs := w.runs()
		require.Len(t, runs, 1, "the run starts at once")
		assert.Equal(t, sec(3), runs[0].at)
		assert.Equal(t, sec(0), runs[0].start)
		assert.Equal(t, sec(3), runs[0].end, "the window is [covered-until, now)")

		// An interval schedule continues from the end of the manual run.
		time.Sleep(20 * time.Second)
		synctest.Wait()
		runs = w.runs()
		require.GreaterOrEqual(t, len(runs), 2)
		assert.Equal(t, sec(3), runs[1].start)
		assert.Equal(t, sec(13), runs[1].end)
		assert.Equal(t, sec(13), runs[1].at)

		mu.Lock()
		assert.Equal(t, []bool{true, false}, manual[:2], "only the run now is manual")
		mu.Unlock()
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunNowCoversUpToNowAndKeepsACronOnItsGrid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		cron, err := s.Cron("0 * * * *", s.WithLocation(time.UTC))
		require.NoError(t, err)
		sch := start(t)
		mustRegister(t, sch, okTask(w), cron, s.WithID("hourly"), s.WithMaxDrift(time.Minute))

		time.Sleep(time.Hour + time.Minute) // the run for [00:00, 01:00) is done
		synctest.Wait()
		time.Sleep(19 * time.Minute) // 01:20
		require.NoError(t, sch.RunNow(context.Background(), "hourly"))
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()

		runs := w.runs()
		require.GreaterOrEqual(t, len(runs), 3)
		assert.Equal(t, 3600*time.Second, runs[0].end)
		assert.Equal(t, time.Hour+20*time.Minute, runs[1].end, "the manual run covers up to now")
		assert.Equal(t, time.Hour, runs[1].start)
		assert.Equal(t, time.Hour+20*time.Minute, runs[2].start, "the next window starts where the manual run ended")
		assert.Equal(t, 2*time.Hour, runs[2].end, "and ends on the cron's grid")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailedManualRunLeavesItsWindowOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, failTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(7 * time.Second)
		require.NoError(t, sch.RunNow(context.Background(), "t"))
		synctest.Wait()
		time.Sleep(11 * time.Second)
		synctest.Wait()

		runs := w.runs()
		require.GreaterOrEqual(t, len(runs), 2)
		assert.Equal(t, sec(7), runs[0].end, "the manual run")
		assert.Equal(t, sec(0), runs[1].start, "its window was not covered, so the next run covers it too")
		assert.Equal(t, sec(17), runs[1].end, "one interval after the manual run's end, as the grid continues from there")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunNowOnATaskThatHasNotBeenScheduledYetHasAnEmptyWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(time.Hour), s.WithID("t"))
		require.NoError(t, sch.RunNow(context.Background(), "t"))
		synctest.Wait()

		runs := w.runs()
		require.Len(t, runs, 1)
		assert.Equal(t, sec(0), runs[0].start)
		assert.Equal(t, sec(0), runs[0].end, "empty window at the time of the call")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunNowGoesThroughTheConcurrencyLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t, s.WithMaxConcurrentRuns(1))
		w := newWindowLog()
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error { time.Sleep(20 * time.Second); return nil },
			every(time.Hour), s.WithID("busy"), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, okTask(w), every(time.Hour), s.WithID("other"), s.WithMaxDrift(time.Hour))
		require.NoError(t, sch.RunNow(context.Background(), "busy"))
		synctest.Wait()
		require.NoError(t, sch.RunNow(context.Background(), "other"))
		synctest.Wait()

		info, _ := sch.Task("other")
		assert.Equal(t, s.StatusQueued, info.Status, "waits for the only slot")
		assert.Empty(t, w.runs())

		time.Sleep(21 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 1, "starts when the slot is free")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestARunNowCountsTowardsTheRunLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("limited"), s.WithMaxRuns(3))
		time.Sleep(2 * time.Second)
		require.NoError(t, sch.RunNow(context.Background(), "limited"))
		synctest.Wait()
		time.Sleep(30 * time.Second)
		synctest.Wait()

		assert.Len(t, w.runs(), 3, "the manual run and two scheduled runs")
		_, registered := sch.Task("limited")
		assert.False(t, registered, "the task completed at its limit")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunNowIsRejectedWhileARunIsInProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs int
		var mu sync.Mutex
		sch := start(t)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			mu.Lock()
			runs++
			mu.Unlock()
			time.Sleep(30 * time.Second)
			return nil
		}, every(time.Hour), s.WithID("long"))
		require.NoError(t, sch.RunNow(context.Background(), "long"))
		synctest.Wait()

		err := sch.RunNow(context.Background(), "long")
		assert.ErrorIs(t, err, s.ErrRunRejected)
		synctest.Wait()
		mu.Lock()
		assert.Equal(t, 1, runs, "no second invocation starts")
		mu.Unlock()
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunNowIsRejectedForASuspendedTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t, s.WithMaxConsecutiveFailures(1))
		mustRegister(t, sch, failTask(newWindowLog()), every(10*time.Second), s.WithID("bad"))
		time.Sleep(15 * time.Second)
		synctest.Wait()
		info, _ := sch.Task("bad")
		require.Equal(t, s.StatusSuspended, info.Status)

		assert.ErrorIs(t, sch.RunNow(context.Background(), "bad"), s.ErrRunRejected)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunNowIsRejectedAfterNotAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t)
		mustRegister(t, sch, okTask(newWindowLog()), every(time.Hour), s.WithID("t"), s.WithNotAfter(time.Now().Add(time.Hour)))
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		_, registered := sch.Task("t")
		if registered {
			assert.ErrorIs(t, sch.RunNow(context.Background(), "t"), s.ErrRunRejected)
		} else {
			assert.ErrorIs(t, sch.RunNow(context.Background(), "t"), s.ErrTaskNotFound, "the task already completed at NotAfter")
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestManualRunIsRecordedAsManual(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newCallsRecordingStore()
		var successManual []bool
		var mu sync.Mutex
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"),
			s.WithSuccessCallback(func(_ context.Context, inv s.InvocationInfo) {
				mu.Lock()
				successManual = append(successManual, inv.Manual())
				mu.Unlock()
			}))
		time.Sleep(3 * time.Second)
		require.NoError(t, sch.RunNow(context.Background(), "t"))
		synctest.Wait()
		time.Sleep(12 * time.Second)
		synctest.Wait()

		calls := store.callsFor("t")
		require.GreaterOrEqual(t, len(calls), 2)
		assert.True(t, calls[0].record.Manual, "the run now")
		assert.False(t, calls[1].record.Manual, "the scheduled run after it")
		mu.Lock()
		assert.Equal(t, []bool{true, false}, successManual[:2], "also in the success callback")
		mu.Unlock()
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPausedTaskDoesNotRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(time.Second)
		require.NoError(t, sch.Pause(context.Background(), "t"))
		time.Sleep(35 * time.Second)
		synctest.Wait()

		assert.Empty(t, w.runs())
		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusPaused, info.Status)
		assert.True(t, info.NextRunTime.IsZero())
		assert.Equal(t, 1, sch.Health().Statuses[s.StatusPaused])
		assert.True(t, sch.Health().Ready(), "a paused task does not make the scheduler unready")
		assert.NoError(t, sch.Pause(context.Background(), "t"), "pausing a paused task succeeds")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPauseDuringARunLetsItFinishAndDoesNotScheduleAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newCallsRecordingStore()
		w := newWindowLog()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			w.add(inv)
			time.Sleep(5 * time.Second)
			return nil
		}, every(10*time.Second), s.WithID("t"))

		time.Sleep(12 * time.Second) // the run that started at 10s is executing until 15s
		require.NoError(t, sch.Pause(context.Background(), "t"))
		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusRunning, info.Status, "running until the run ends")

		time.Sleep(30 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 1, "the task is not scheduled again")
		assert.Len(t, store.callsFor("t"), 1, "the finished run was recorded")
		info, _ = sch.Task("t")
		assert.Equal(t, s.StatusPaused, info.Status)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPauseDropsAQueuedRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var callbacks int
		var mu sync.Mutex
		count := func() { mu.Lock(); callbacks++; mu.Unlock() }
		w := newWindowLog()
		sch := start(t, s.WithMaxConcurrentRuns(1))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error { time.Sleep(20 * time.Second); return nil },
			every(time.Hour), s.WithID("busy"), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, okTask(w), every(time.Hour), s.WithID("queued"), s.WithMaxDrift(time.Hour),
			s.WithSuccessCallback(func(context.Context, s.InvocationInfo) { count() }),
			s.WithSkipCallback(func(context.Context, s.InvocationInfo) { count() }))
		require.NoError(t, sch.RunNow(context.Background(), "busy"))
		synctest.Wait()
		require.NoError(t, sch.RunNow(context.Background(), "queued"))
		synctest.Wait()
		info, _ := sch.Task("queued")
		require.Equal(t, s.StatusQueued, info.Status)

		require.NoError(t, sch.Pause(context.Background(), "queued"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.Empty(t, w.runs(), "the queued run is not executed")
		mu.Lock()
		assert.Zero(t, callbacks, "and none of its callbacks is called")
		mu.Unlock()
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPauseKeepsSavedState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := s.NewMemoryStateStore()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		before, found, err := store.Load(context.Background(), "t")
		require.NoError(t, err)
		require.True(t, found)

		require.NoError(t, sch.Pause(context.Background(), "t"))
		time.Sleep(time.Minute)
		synctest.Wait()
		after, found, err := store.Load(context.Background(), "t")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, before, after, "pausing deletes and changes nothing")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestResumeWithinDriftRunsTheMissedWindowAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(30*time.Second))
		time.Sleep(12 * time.Second) // [0s, 10s) ran at 10s
		require.NoError(t, sch.Pause(context.Background(), "t"))
		time.Sleep(13 * time.Second) // 25s
		require.NoError(t, sch.Resume(context.Background(), "t"))
		synctest.Wait()

		runs := w.runs()
		require.Len(t, runs, 2)
		assert.Equal(t, sec(10), runs[1].start)
		assert.Equal(t, sec(20), runs[1].end)
		assert.Equal(t, sec(25), runs[1].at, "at once")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestResumeAfterALongPauseSkipsOnceAndMerges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var skips int
		var mu sync.Mutex
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
			s.WithSkipCallback(func(context.Context, s.InvocationInfo) { mu.Lock(); skips++; mu.Unlock() }))
		time.Sleep(12 * time.Second)
		require.NoError(t, sch.Pause(context.Background(), "t"))
		time.Sleep(83 * time.Second) // 95s
		synctest.Wait()
		mu.Lock()
		assert.Zero(t, skips, "nothing is skipped while paused")
		mu.Unlock()

		require.NoError(t, sch.Resume(context.Background(), "t"))
		time.Sleep(10 * time.Second)
		synctest.Wait()
		mu.Lock()
		assert.Equal(t, 1, skips, "the late run is skipped once")
		mu.Unlock()
		runs := w.runs()
		require.Len(t, runs, 2)
		assert.Equal(t, sec(10), runs[1].start)
		assert.Equal(t, sec(100), runs[1].end)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestPauseDoesNotSurviveARestartOrAReplacement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("restarted"))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("replaced"))
		require.NoError(t, sch.Pause(context.Background(), "restarted"))
		require.NoError(t, sch.Pause(context.Background(), "replaced"))

		replacementRuns := newWindowLog()
		mustRegister(t, sch, okTask(replacementRuns), every(10*time.Second), s.WithID("replaced"))
		time.Sleep(12 * time.Second)
		synctest.Wait()
		assert.NotEmpty(t, replacementRuns.runs(), "a replacement is not paused")
		info, _ := sch.Task("restarted")
		assert.Equal(t, s.StatusPaused, info.Status)

		require.NoError(t, sch.Stop(context.Background()))
		require.NoError(t, sch.Start(t.Context()))
		time.Sleep(12 * time.Second)
		synctest.Wait()
		info, _ = sch.Task("restarted")
		assert.NotEqual(t, s.StatusPaused, info.Status, "a stop and start ends the pause")
		assert.NotEmpty(t, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestAPausedTaskCanBeRunNowAndStaysPaused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		require.NoError(t, sch.Pause(context.Background(), "t"))
		time.Sleep(3 * time.Second)
		require.NoError(t, sch.RunNow(context.Background(), "t"))
		synctest.Wait()
		time.Sleep(30 * time.Second)
		synctest.Wait()

		assert.Len(t, w.runs(), 1, "only the manual run")
		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusPaused, info.Status)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestResumingATaskThatIsNotPausedChangesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(time.Second)
		require.NoError(t, sch.Resume(context.Background(), "t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()

		runs := w.runs()
		require.Len(t, runs, 2)
		assert.Equal(t, sec(10), runs[0].end)
		assert.Equal(t, sec(20), runs[1].end, "the schedule is undisturbed")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
