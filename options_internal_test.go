package crunner

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSchedulerDefaults(t *testing.T) {
	s := New().(*internalScheduler)
	assert.Equal(t, 30*24*time.Hour, s.taskTimeout)
	assert.Equal(t, time.Minute, s.scheduleTimeout)
	assert.Equal(t, 100, s.queueSize)
	assert.Equal(t, 100, cap(s.newTaskCh))
	assert.Equal(t, 100, cap(s.tasksIn))
	assert.Equal(t, 100, cap(s.doneCh))
}

func TestSchedulerOptionsAndQueueClamp(t *testing.T) {
	s := New(WithTaskTimeout(5*time.Second), WithScheduleTimeout(time.Second), WithQueueSize(7)).(*internalScheduler)
	assert.Equal(t, 5*time.Second, s.taskTimeout)
	assert.Equal(t, time.Second, s.scheduleTimeout)
	assert.Equal(t, 7, cap(s.tasksIn))

	for _, n := range []int{0, -5} {
		s := New(WithQueueSize(n)).(*internalScheduler)
		assert.Equal(t, 1, s.queueSize)
		assert.Equal(t, 1, cap(s.newTaskCh))
		assert.Equal(t, 1, cap(s.tasksIn))
		assert.Equal(t, 1, cap(s.doneCh))
	}
}

func TestMaxConcurrentRunsOption(t *testing.T) {
	assert.Equal(t, 0, New().(*internalScheduler).maxConcurrentRuns)
	assert.Equal(t, 3, New(WithMaxConcurrentRuns(3)).(*internalScheduler).maxConcurrentRuns)
	assert.Equal(t, 0, New(WithMaxConcurrentRuns(-2)).(*internalScheduler).maxConcurrentRuns)
}

func TestPriorityOption(t *testing.T) {
	assert.Equal(t, 0, WithDefaultOptions().Priority)

	opts := WithDefaultOptions()
	WithPriority(-5)(&opts)
	assert.Equal(t, -5, opts.Priority)
}

func TestStateStoreOption(t *testing.T) {
	_, isMemory := New().(*internalScheduler).stateStore.(*MemoryStateStore)
	assert.True(t, isMemory)

	custom := NewMemoryStateStore()
	assert.Same(t, custom, New(WithStateStore(custom)).(*internalScheduler).stateStore)

	kept, isMemory := New(WithStateStore(nil)).(*internalScheduler).stateStore.(*MemoryStateStore)
	assert.True(t, isMemory)
	assert.NotNil(t, kept)
}

func TestMaxConsecutiveFailuresOption(t *testing.T) {
	assert.Equal(t, 10, New().(*internalScheduler).maxConsecutiveFailures)
	assert.Equal(t, 3, New(WithMaxConsecutiveFailures(3)).(*internalScheduler).maxConsecutiveFailures)
	assert.Equal(t, 0, New(WithMaxConsecutiveFailures(0)).(*internalScheduler).maxConsecutiveFailures)
	assert.Equal(t, 0, New(WithMaxConsecutiveFailures(-4)).(*internalScheduler).maxConsecutiveFailures)
}
