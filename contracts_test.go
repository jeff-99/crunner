package crunner_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

func TestMemoryStateStoreIsSafeForConcurrentUse(t *testing.T) {
	store := s.NewMemoryStateStore()
	ctx := context.Background()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				id := fmt.Sprintf("task-%d", i%5)
				_ = store.Record(ctx, s.TaskState{TaskID: id, Count: i}, s.InvocationRecord{})
				_, _, _ = store.Load(ctx, id)
				if i%7 == 0 {
					_ = store.Delete(ctx, id)
				}
			}
		}()
	}
	wg.Wait()
}

// ctxHonouringStore blocks every Record until its context ends and then returns the context's error.
type ctxHonouringStore struct{ *s.MemoryStateStore }

func (c ctxHonouringStore) Record(ctx context.Context, _ s.TaskState, _ s.InvocationRecord) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestStoreThatHonoursItsContextIsNotWaitedForBeyondIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t, s.WithStateStore(ctxHonouringStore{s.NewMemoryStateStore()}), s.WithScheduleTimeout(time.Second))
		w := newWindowLog()
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()

		assert.Len(t, w.runs(), 2, "the scheduler is not held up by a store that is slow to answer")
		h := sch.Health()
		assert.Equal(t, int64(2), h.StoreErrors, "each call that ran out of time counts as failed")
		assert.ErrorIs(t, h.LastStoreError, context.DeadlineExceeded)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestAFailedSaveDoesNotChangeARunningScheduler(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		store.set(func() { store.recordErr = errors.New("cannot save") })
		w := newWindowLog()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(12 * time.Second) // the first run, for [0s, 10s), succeeded and could not be saved
		store.set(func() { store.recordErr = nil })
		time.Sleep(10 * time.Second)
		synctest.Wait()

		runs := w.runs()
		if assert.Len(t, runs, 2) {
			assert.Equal(t, sec(10), runs[1].start, "the next window continues from the scheduler's own progress")
			assert.Equal(t, sec(20), runs[1].end)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestWindowRepeatsAfterARestartFollowingAFailedSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		first := start(t, s.WithStateStore(store))
		mustRegister(t, first, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(15 * time.Second) // [0s, 10s) ran and was saved
		store.set(func() { store.recordErr = errors.New("cannot save") })
		time.Sleep(10 * time.Second) // [10s, 20s) ran at 20s and could not be saved
		synctest.Wait()
		assert.NoError(t, first.Stop(context.Background()))
		before := len(w.runs())
		assert.Equal(t, 2, before)

		store.set(func() { store.recordErr = nil })
		second := start(t, s.WithStateStore(store))
		mustRegister(t, second, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(time.Second)
		synctest.Wait()

		runs := w.runs()
		if assert.Greater(t, len(runs), before) {
			assert.Equal(t, sec(10), runs[before].start, "resumes from the last saved point")
			assert.Equal(t, sec(20), runs[before].end, "and runs the window that already ran again")
		}
		assert.NoError(t, second.Stop(context.Background()))
	})
}

func TestWindowRepeatsAfterACrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := s.NewMemoryStateStore()
		w := newWindowLog()
		// What a process saved before it ended in the middle of its run for [10s, 20s).
		assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "t", CoveredUntil: w.t0.Add(10 * time.Second)}, s.InvocationRecord{}))
		time.Sleep(22 * time.Second)

		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(time.Second)
		synctest.Wait()

		runs := w.runs()
		if assert.NotEmpty(t, runs) {
			assert.Equal(t, sec(10), runs[0].start, "the window that was not saved as covered runs again")
			assert.Equal(t, sec(20), runs[0].end)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

// repeatingSchedule never advances: it returns the reference time it was given.
type repeatingSchedule struct{}

func (repeatingSchedule) Next(_ context.Context, start time.Time, last *time.Time) (time.Time, error) {
	if last != nil {
		return *last, nil
	}
	return start.Add(time.Second), nil
}

func TestAScheduleThatDoesNotAdvanceIsAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := s.NewMemoryStateStore()
		w := newWindowLog()
		assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "t", CoveredUntil: w.t0.Add(-time.Hour)}, s.InvocationRecord{}))

		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), repeatingSchedule{}, s.WithID("t"))
		time.Sleep(time.Second)
		synctest.Wait()

		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusStalled, info.Status)
		assert.ErrorContains(t, info.Problem, "did not advance")
		assert.Empty(t, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBuiltInSchedulesAreDeterministic(t *testing.T) {
	cron, err := s.Cron("*/5 * * * *", s.WithLocation(time.UTC))
	assert.NoError(t, err)
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	last := start.Add(5 * time.Minute)
	for name, schedule := range map[string]s.Schedule{"every": s.Every(10 * time.Second), "cron": cron, "at": s.At(start.Add(time.Hour))} {
		for _, ref := range []*time.Time{nil, &last} {
			a, errA := schedule.Next(context.Background(), start, ref)
			b, errB := schedule.Next(context.Background(), start, ref)
			assert.Equal(t, errA, errB, name)
			assert.Equal(t, a, b, "%s returns the same time for the same arguments", name)
		}
	}
}
