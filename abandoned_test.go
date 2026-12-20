package crunner_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	s "github.com/jeff-99/crunner"
)

// savedCall is one call of Record: the state and the invocation record that were saved together.
type savedCall struct {
	state  s.TaskState
	record s.InvocationRecord
}

// callsRecordingStore keeps every Record call, and delegates to an in-memory store.
type callsRecordingStore struct {
	*s.MemoryStateStore
	mu    sync.Mutex
	calls []savedCall
}

func newCallsRecordingStore() *callsRecordingStore {
	return &callsRecordingStore{MemoryStateStore: s.NewMemoryStateStore()}
}

func (c *callsRecordingStore) Record(ctx context.Context, state s.TaskState, run s.InvocationRecord) error {
	c.mu.Lock()
	c.calls = append(c.calls, savedCall{state, run})
	c.mu.Unlock()
	return c.MemoryStateStore.Record(ctx, state, run)
}

func (c *callsRecordingStore) callsFor(id string) []savedCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []savedCall
	for _, call := range c.calls {
		if call.state.TaskID == id {
			out = append(out, call)
		}
	}
	return out
}

// holdTheOnlySlot registers a task that takes the scheduler's only concurrent slot d from now until hold later.
func holdTheOnlySlot(t *testing.T, sch *s.Scheduler, d, hold time.Duration) {
	t.Helper()
	mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
		time.Sleep(hold)
		return nil
	}, s.At(time.Now().Add(d)), s.WithID("hog"), s.WithMaxDrift(time.Hour))
}

// registerFailingVictim registers a task that fails every attempt, has a retry policy and a short drift, so
// that a retry waiting for the slot is dropped. Its first attempt for window [0s, 10s) fails at 10s.
func registerFailingVictim(t *testing.T, sch *s.Scheduler, opts ...s.SchedulingOption) {
	t.Helper()
	opts = append([]s.SchedulingOption{
		s.WithID("victim"), s.WithMaxDrift(5 * time.Second),
		s.WithRetry(s.RetryPolicy{MaxRetries: 3, InitialDelay: time.Second}),
	}, opts...)
	mustRegister(t, sch, func(context.Context, *s.Invocation) error { return errors.New("boom") }, every(10*time.Second), opts...)
}

func TestDroppedRetryIsRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newCallsRecordingStore()
		sch := start(t, s.WithStateStore(store), s.WithMaxConcurrentRuns(1))
		registerFailingVictim(t, sch)
		time.Sleep(10*time.Second + 200*time.Millisecond) // attempt 1 failed at 10s, its retry is due at 11s
		holdTheOnlySlot(t, sch, 300*time.Millisecond, 25*time.Second)
		time.Sleep(40 * time.Second)
		synctest.Wait()

		calls := store.callsFor("victim")
		require.GreaterOrEqual(t, len(calls), 2)
		first, dropped := calls[0], calls[1]
		assert.Equal(t, s.OutcomeFailed, first.record.Outcome)
		assert.Equal(t, 1, first.record.Attempt)
		assert.Zero(t, first.state.Count, "an attempt that is retried does not change the counts")

		assert.Equal(t, s.OutcomeAbandoned, dropped.record.Outcome)
		assert.Equal(t, 2, dropped.record.Attempt, "the attempt the retry would have been")
		assert.Equal(t, first.record.ID, dropped.record.ID, "the same invocation")
		assert.Equal(t, first.record.Window, dropped.record.Window)
		assert.Equal(t, "boom", dropped.record.Error)
		assert.True(t, dropped.record.StartedAt.IsZero() && dropped.record.FinishedAt.IsZero(), "nothing ran")
		assert.Equal(t, 1, dropped.state.Count, "the invocation's final outcome reaches the store")
		assert.Equal(t, 1, dropped.state.Failed)
		assert.Equal(t, "boom", dropped.state.LastError)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestDroppedRetryReachingARunLimitIsPersisted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newCallsRecordingStore()
		sch := start(t, s.WithStateStore(store), s.WithMaxConcurrentRuns(1))
		var completed []s.CompletionReason
		var mu sync.Mutex
		registerFailingVictim(t, sch, s.WithMaxRuns(1), s.WithCompletedCallback(func(_ context.Context, _ s.TaskInfo, r s.CompletionReason) {
			mu.Lock()
			completed = append(completed, r)
			mu.Unlock()
		}))
		time.Sleep(10*time.Second + 200*time.Millisecond)
		holdTheOnlySlot(t, sch, 300*time.Millisecond, 25*time.Second)
		time.Sleep(40 * time.Second)
		synctest.Wait()

		_, registered := sch.Task("victim")
		assert.False(t, registered, "the task completed at its run limit")
		saved, found, err := store.Load(context.Background(), "victim")
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, 1, saved.Count, "the store holds the count that reached the limit")
		assert.NoError(t, sch.Stop(context.Background()))

		// After a restart on the same store the limit still holds: the task completes without running.
		again := start(t, s.WithStateStore(store))
		var ran bool
		var secondCompleted []s.CompletionReason
		mustRegister(t, again, func(context.Context, *s.Invocation) error { ran = true; return nil }, every(10*time.Second),
			s.WithID("victim"), s.WithMaxRuns(1), s.WithCompletedCallback(func(_ context.Context, _ s.TaskInfo, r s.CompletionReason) {
				mu.Lock()
				secondCompleted = append(secondCompleted, r)
				mu.Unlock()
			}))
		time.Sleep(30 * time.Second)
		synctest.Wait()
		assert.False(t, ran, "the limit holds after a restart")
		mu.Lock()
		assert.Equal(t, []s.CompletionReason{s.CompletedMaxRuns}, secondCompleted)
		mu.Unlock()
		assert.NoError(t, again.Stop(context.Background()))
	})
}

func TestRunFinishingDuringRemovalIsNotSaved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newCallsRecordingStore()
		sch := start(t, s.WithStateStore(store))
		var removed, succeeded int
		var mu sync.Mutex
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			time.Sleep(5 * time.Second)
			return nil
		}, every(10*time.Second), s.WithID("leaving"),
			s.WithRemovedCallback(func(context.Context) { mu.Lock(); removed++; mu.Unlock() }),
			s.WithSuccessCallback(func(context.Context, s.InvocationInfo) { mu.Lock(); succeeded++; mu.Unlock() }))

		time.Sleep(12 * time.Second) // the first run started at 10s and is executing until 15s
		require.NoError(t, sch.RemoveTask(context.Background(), "leaving"))
		time.Sleep(10 * time.Second)
		synctest.Wait()

		assert.Empty(t, store.callsFor("leaving"), "nothing of the removed task reaches the store")
		_, found, err := store.Load(context.Background(), "leaving")
		assert.NoError(t, err)
		assert.False(t, found)
		mu.Lock()
		assert.Equal(t, 1, removed, "the removed callback is called once")
		assert.Equal(t, 1, succeeded, "the run still finishes and calls its success callback")
		mu.Unlock()
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
