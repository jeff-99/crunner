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

func TestHealthOfASchedulerThatHasNotStarted(t *testing.T) {
	sch := s.New()
	mustRegister(t, sch, okTask(newWindowLog()), every(time.Minute), s.WithID("a"))
	mustRegister(t, sch, okTask(newWindowLog()), every(time.Minute), s.WithID("b"))

	h := sch.Health()
	assert.False(t, h.Running)
	assert.False(t, h.Ready())
	assert.Equal(t, 2, h.Registered)
	assert.Equal(t, map[s.TaskStatus]int{s.StatusIdle: 2}, h.Statuses)
	assert.Zero(t, h.StoreErrors)
	assert.NoError(t, h.LastStoreError)
	assert.True(t, h.LastStoreErrorAt.IsZero())
}

func TestHealthOfAReadySchedulerAndOfAStalledTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t)
		mustRegister(t, sch, okTask(newWindowLog()), every(time.Minute), s.WithID("a"))
		mustRegister(t, sch, okTask(newWindowLog()), every(time.Minute), s.WithID("b"))
		time.Sleep(time.Second)
		synctest.Wait()

		h := sch.Health()
		assert.True(t, h.Running)
		assert.True(t, h.Ready())
		assert.Equal(t, map[s.TaskStatus]int{s.StatusWaiting: 2}, h.Statuses)

		mustRegister(t, sch, okTask(newWindowLog()), erroringSchedule{err: errors.New("broken")}, s.WithID("stalled"))
		time.Sleep(time.Second)
		synctest.Wait()
		h = sch.Health()
		assert.Equal(t, 3, h.Registered)
		assert.Equal(t, 1, h.Statuses[s.StatusStalled])
		assert.False(t, h.Ready(), "a stalled task makes the scheduler unready")

		assert.NoError(t, sch.Stop(context.Background()))
		assert.False(t, sch.Health().Running)
	})
}

func TestSuspendedTasksDoNotMakeTheSchedulerUnready(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t, s.WithMaxConsecutiveFailures(1))
		mustRegister(t, sch, failTask(newWindowLog()), every(10*time.Second), s.WithID("bad"))
		time.Sleep(15 * time.Second)
		synctest.Wait()

		h := sch.Health()
		assert.Equal(t, 1, h.Statuses[s.StatusSuspended])
		assert.True(t, h.Ready())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestHealthCountsFailedStoreCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		recordErr, deleteErr := errors.New("cannot record"), errors.New("cannot delete")
		store := newTestStore()
		store.set(func() { store.recordErr = recordErr })
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second) // two runs, each of whose records fails
		synctest.Wait()

		h := sch.Health()
		assert.Equal(t, int64(2), h.StoreErrors)
		assert.ErrorIs(t, h.LastStoreError, recordErr)
		assert.False(t, h.LastStoreErrorAt.IsZero())

		store.set(func() { store.deleteErr = deleteErr })
		assert.Error(t, sch.RemoveTask(context.Background(), "t"))
		h = sch.Health()
		assert.Equal(t, int64(3), h.StoreErrors)
		assert.ErrorIs(t, h.LastStoreError, deleteErr)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailedStoreCallsAreCountedByOperation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		store := newTestStore()
		store.set(func() { store.loadErr = errors.New("cannot load") })
		sch := start(t, h.options(s.WithStateStore(store))...)
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(2 * time.Second) // loads fail at 0s, 1s
		synctest.Wait()

		attrs := func(op string) map[string]string { return map[string]string{"operation": op} }
		rm := h.metrics(t)
		assert.Equal(t, int64(2), counterValue(rm, "crunner.store.errors", attrs("load")))
		assert.Zero(t, counterValue(rm, "crunner.store.errors", attrs("record")), "calls that succeed are not counted")

		store.set(func() {
			store.loadErr = nil
			store.recordErr = errors.New("cannot record")
			store.deleteErr = errors.New("cannot delete")
		})
		time.Sleep(30 * time.Second) // loads again, then runs whose records fail
		synctest.Wait()
		assert.Error(t, sch.RemoveTask(context.Background(), "t"))
		rm = h.metrics(t)
		assert.Equal(t, int64(2), counterValue(rm, "crunner.store.errors", attrs("load")))
		assert.Greater(t, counterValue(rm, "crunner.store.errors", attrs("record")), int64(0))
		assert.Equal(t, int64(1), counterValue(rm, "crunner.store.errors", attrs("delete")))
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
