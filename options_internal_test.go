package crunner

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSchedulerDefaults(t *testing.T) {
	s := New()
	assert.Equal(t, 30*24*time.Hour, s.taskTimeout)
	assert.Equal(t, time.Minute, s.scheduleTimeout)
	assert.Equal(t, 100, s.queueSize)
	assert.Equal(t, 100, cap(s.newTaskCh))
	assert.Equal(t, 100, cap(s.tasksIn))
	assert.Equal(t, 100, cap(s.doneCh))
}

func TestSchedulerOptionsAndQueueClamp(t *testing.T) {
	s := New(WithTaskTimeout(5*time.Second), WithScheduleTimeout(time.Second), WithQueueSize(7))
	assert.Equal(t, 5*time.Second, s.taskTimeout)
	assert.Equal(t, time.Second, s.scheduleTimeout)
	assert.Equal(t, 7, cap(s.tasksIn))

	for _, n := range []int{0, -5} {
		s := New(WithQueueSize(n))
		assert.Equal(t, 1, s.queueSize)
		assert.Equal(t, 1, cap(s.newTaskCh))
		assert.Equal(t, 1, cap(s.tasksIn))
		assert.Equal(t, 1, cap(s.doneCh))
	}
}

func TestMaxConcurrentRunsOption(t *testing.T) {
	assert.Equal(t, 0, New().maxConcurrentRuns)
	assert.Equal(t, 3, New(WithMaxConcurrentRuns(3)).maxConcurrentRuns)
	assert.Equal(t, 0, New(WithMaxConcurrentRuns(-2)).maxConcurrentRuns)
}

func TestPriorityOption(t *testing.T) {
	assert.Equal(t, 0, defaultSchedulingOptions().Priority)

	opts := defaultSchedulingOptions()
	assert.NoError(t, WithPriority(-5)(&opts))
	assert.Equal(t, -5, opts.Priority)
}

func TestStateStoreOption(t *testing.T) {
	_, isMemory := New().stateStore.(*MemoryStateStore)
	assert.True(t, isMemory)

	custom := NewMemoryStateStore()
	assert.Same(t, custom, New(WithStateStore(custom)).stateStore)

	kept, isMemory := New(WithStateStore(nil)).stateStore.(*MemoryStateStore)
	assert.True(t, isMemory)
	assert.NotNil(t, kept)
}

func TestMaxConsecutiveFailuresOption(t *testing.T) {
	assert.Equal(t, 10, New().maxConsecutiveFailures)
	assert.Equal(t, 3, New(WithMaxConsecutiveFailures(3)).maxConsecutiveFailures)
	assert.Equal(t, 0, New(WithMaxConsecutiveFailures(0)).maxConsecutiveFailures)
	assert.Equal(t, 0, New(WithMaxConsecutiveFailures(-4)).maxConsecutiveFailures)
}

func TestOptionsReportTheirOwnErrors(t *testing.T) {
	opts := defaultSchedulingOptions()
	assert.Error(t, WithSuccessCallback(nil)(&opts))
	assert.Error(t, WithErrorCallback(nil)(&opts))
	assert.Error(t, WithSkipCallback(nil)(&opts))
	assert.Error(t, WithRemovedCallback(nil)(&opts))
	assert.Error(t, WithCompletedCallback(nil)(&opts))
	assert.Error(t, WithMaxRuns(0)(&opts))
	assert.Error(t, WithMaxDrift(-time.Second)(&opts))
	assert.Error(t, WithRetry(RetryPolicy{})(&opts))
	assert.Nil(t, opts.OnSuccess)
	assert.Nil(t, opts.MaxRuns)
	assert.Nil(t, opts.Retry)
	assert.Equal(t, 30*time.Second, opts.MaxDrift)
}
