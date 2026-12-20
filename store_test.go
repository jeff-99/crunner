package crunner_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

// testStore wraps the memory store, counts calls, remembers records and can inject errors.
type testStore struct {
	mem *s.MemoryStateStore

	mu        sync.Mutex
	loads     int
	loadTimes []time.Time
	deletes   int
	records   []s.InvocationRecord
	states    []s.TaskState
	loadErr   error
	recordErr error
	deleteErr error
}

func newTestStore() *testStore { return &testStore{mem: s.NewMemoryStateStore()} }

func (ts *testStore) Load(ctx context.Context, id string) (s.TaskState, bool, error) {
	ts.mu.Lock()
	ts.loads++
	ts.loadTimes = append(ts.loadTimes, time.Now())
	err := ts.loadErr
	ts.mu.Unlock()
	if err != nil {
		return s.TaskState{}, false, err
	}
	return ts.mem.Load(ctx, id)
}

func (ts *testStore) Record(ctx context.Context, state s.TaskState, run s.InvocationRecord) error {
	ts.mu.Lock()
	ts.records = append(ts.records, run)
	ts.states = append(ts.states, state)
	err := ts.recordErr
	ts.mu.Unlock()
	if err != nil {
		return err
	}
	return ts.mem.Record(ctx, state, run)
}

func (ts *testStore) Delete(ctx context.Context, id string) error {
	ts.mu.Lock()
	ts.deletes++
	err := ts.deleteErr
	ts.mu.Unlock()
	if err != nil {
		return err
	}
	return ts.mem.Delete(ctx, id)
}

func (ts *testStore) set(f func()) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	f()
}

func (ts *testStore) snapshot() (recs []s.InvocationRecord, states []s.TaskState) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return append([]s.InvocationRecord(nil), ts.records...), append([]s.TaskState(nil), ts.states...)
}

func (ts *testStore) loadCount() int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.loads
}

func TestMemoryStateStore(t *testing.T) {
	ctx := context.Background()
	m := s.NewMemoryStateStore()

	_, found, err := m.Load(ctx, "a")
	assert.NoError(t, err)
	assert.False(t, found)

	st := s.TaskState{TaskID: "a", CoveredUntil: time.Unix(10, 0), Count: 2, LastError: "boom"}
	assert.NoError(t, m.Record(ctx, st, s.InvocationRecord{TaskID: "a"}))
	got, found, err := m.Load(ctx, "a")
	assert.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, st, got)

	assert.NoError(t, m.Delete(ctx, "a"))
	_, found, _ = m.Load(ctx, "a")
	assert.False(t, found)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = m.Record(ctx, s.TaskState{TaskID: "c", Count: i}, s.InvocationRecord{})
			_, _, _ = m.Load(ctx, "c")
			_ = m.Delete(ctx, "d")
		}()
	}
	wg.Wait()
}

func okTask(w *windowLog) s.Task {
	return func(ctx context.Context, inv *s.Invocation) error {
		w.add(inv)
		return nil
	}
}

func failTask(w *windowLog) s.Task {
	return func(ctx context.Context, inv *s.Invocation) error {
		w.add(inv)
		return errors.New("boom")
	}
}

func TestResumeAfterProcessRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, okTask(w), every(10*time.Second), s.WithID("import"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))

		b := s.New(s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("import"))
		info, _ := b.Task("import")
		assert.Zero(t, info.Count, "state is loaded when the task is first scheduled, not at registration")

		assert.NoError(t, b.Start(t.Context()))
		synctest.Wait()
		info, _ = b.Task("import")
		assert.Equal(t, 2, info.Count)
		assert.Equal(t, 2, info.Succeeded)

		time.Sleep(6 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Len(t, runs, 3) {
			assert.Equal(t, windowRun{sec(20), sec(30), sec(30)}, runs[2])
		}
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestFailedWindowRunsAgainAfterQuickRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, failTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))

		time.Sleep(14 * time.Second)
		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("t"))
		synctest.Wait()
		runs := w.runs()
		if assert.GreaterOrEqual(t, len(runs), 2) {
			assert.Equal(t, windowRun{0, sec(10), sec(25)}, runs[1])
		}
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestFailedWindowIsMergedAfterLongDowntime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, failTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))

		time.Sleep(72 * time.Second)
		var skips skipRecord
		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("t"), skips.cb())
		time.Sleep(10 * time.Second)
		synctest.Wait()
		assert.Len(t, skips.get(), 1)
		runs := w.runs()
		if assert.Len(t, runs, 2) {
			assert.Equal(t, windowRun{0, sec(90), sec(90)}, runs[1])
		}
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestSavedStateBeatsNotBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "bf", CoveredUntil: w.t0.Add(-500 * time.Second)}, s.InvocationRecord{}))

		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("bf"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-1000*time.Second)))
		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.NotEmpty(t, runs) {
			assert.Equal(t, sec(-500), runs[0].start)
		}
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestFailedBackfillWindowRunsAgainAfterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		a := start(t, s.WithStateStore(store))
		mustRegister(t, a, failTask(w), every(10*time.Second), s.WithID("bf"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-100*time.Second)))
		time.Sleep(time.Second)
		synctest.Wait()
		assert.NoError(t, a.Stop(context.Background()))

		before := len(w.runs())
		b := start(t, s.WithStateStore(store))
		mustRegister(t, b, okTask(w), every(10*time.Second), s.WithID("bf"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-100*time.Second)))
		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Greater(t, len(runs), before) {
			assert.Equal(t, sec(-100), runs[before].start)
			assert.Equal(t, sec(-90), runs[before].end)
		}
		assert.NoError(t, b.Stop(context.Background()))
	})
}

func TestLoadErrorKeepsTaskUnscheduledAndTheNextStartLoadsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "bf", CoveredUntil: w.t0.Add(-50 * time.Second)}, s.InvocationRecord{}))
		store.set(func() { store.loadErr = errors.New("store down") })

		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("bf"),
			s.WithBackfill(), s.WithNotBefore(w.t0.Add(-100*time.Second)))
		time.Sleep(15 * time.Second)
		synctest.Wait()
		assert.Empty(t, w.runs(), "no fallback to fresh state")
		info, _ := sch.Task("bf")
		assert.True(t, info.NextRunTime.IsZero())

		store.set(func() { store.loadErr = nil })
		assert.NoError(t, sch.Stop(context.Background()))
		assert.NoError(t, sch.Start(t.Context()))
		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.NotEmpty(t, runs) {
			assert.Equal(t, sec(-50), runs[0].start, "resumes from the saved point")
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestStopAndStartDoNotReloadOrLoseProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.NoError(t, sch.Stop(context.Background()))
		assert.NoError(t, sch.Start(t.Context()))
		synctest.Wait()
		info, _ := sch.Task("t")
		assert.Equal(t, 2, info.Count)
		assert.Equal(t, 1, store.loadCount())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func recordsOf(store *testStore, id string) (recs []s.InvocationRecord, states []s.TaskState) {
	all, allStates := store.snapshot()
	for i, r := range all {
		if r.TaskID == id {
			recs = append(recs, r)
			states = append(states, allStates[i])
		}
	}
	return
}

func TestRecordsFailureAndSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		t0 := time.Now()
		var calls atomic.Int32
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if calls.Add(1) == 1 {
				time.Sleep(2 * time.Second)
				return errors.New("boom")
			}
			return nil
		}, every(10*time.Second), s.WithID("t"))

		time.Sleep(21 * time.Second)
		synctest.Wait()
		recs, states := recordsOf(store, "t")
		if assert.Len(t, recs, 2) {
			assert.Equal(t, s.OutcomeFailed, recs[0].Outcome)
			assert.Equal(t, "boom", recs[0].Error)
			assert.Equal(t, t0, recs[0].Window.Start)
			assert.Equal(t, t0.Add(10*time.Second), recs[0].Window.End)
			assert.Equal(t, t0.Add(10*time.Second), recs[0].ExpectedAt)
			assert.Equal(t, t0.Add(10*time.Second), recs[0].StartedAt)
			assert.Equal(t, t0.Add(12*time.Second), recs[0].FinishedAt)
			assert.Equal(t, t0, states[0].CoveredUntil)
			assert.Equal(t, 1, states[0].Count)
			assert.Equal(t, 1, states[0].Failed)
			assert.Equal(t, "boom", states[0].LastError)

			assert.Equal(t, s.OutcomeSucceeded, recs[1].Outcome)
			assert.Equal(t, t0.Add(20*time.Second), recs[1].Window.End)
			assert.Equal(t, t0.Add(20*time.Second), states[1].CoveredUntil)
			assert.Equal(t, 2, states[1].Count)
			assert.Equal(t, 1, states[1].Succeeded)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRecordsSkip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		t0 := time.Now()
		var gateRuns atomic.Int32
		sch := start(t, s.WithStateStore(store), s.WithMaxConcurrentRuns(1))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if gateRuns.Add(1) == 1 {
				time.Sleep(20 * time.Second)
			}
			return nil
		}, every(5*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(3*time.Second))

		time.Sleep(26 * time.Second)
		synctest.Wait()
		recs, states := recordsOf(store, "t")
		if assert.NotEmpty(t, recs) {
			assert.Equal(t, s.OutcomeSkipped, recs[0].Outcome)
			assert.Equal(t, t0, recs[0].Window.Start)
			assert.Equal(t, t0.Add(10*time.Second), recs[0].Window.End)
			assert.Equal(t, t0.Add(25*time.Second), recs[0].SkippedAt)
			assert.Equal(t, t0, states[0].CoveredUntil)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRemovedTaskIsNotRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, s.SimpleTask(func(ctx context.Context) error {
			time.Sleep(10 * time.Second)
			return nil
		}), every(10*time.Second), s.WithID("t"))

		time.Sleep(12 * time.Second)
		synctest.Wait()
		assert.NoError(t, sch.RemoveTask(context.Background(), "t"))
		time.Sleep(20 * time.Second)
		synctest.Wait()
		recs, _ := recordsOf(store, "t")
		assert.Empty(t, recs)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSaveErrorDoesNotStopTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		store.set(func() { store.recordErr = errors.New("disk full") })
		w := newWindowLog()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.Equal(t, []windowRun{{0, sec(10), sec(10)}, {sec(10), sec(20), sec(20)}}, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRemoveTaskDeletesStateAndStartsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		_, found, _ := store.mem.Load(context.Background(), "t")
		assert.True(t, found)

		assert.NoError(t, sch.RemoveTask(context.Background(), "t"))
		_, found, _ = store.mem.Load(context.Background(), "t")
		assert.False(t, found)

		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Len(t, runs, 3) {
			assert.Equal(t, windowRun{sec(25), sec(35), sec(35)}, runs[2])
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRemoveTaskWhileIdleDeletesState(t *testing.T) {
	store := newTestStore()
	assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "t", CoveredUntil: time.Unix(5, 0)}, s.InvocationRecord{}))
	sch := s.New(s.WithStateStore(store))
	mustRegister(t, sch, okTask(newWindowLog()), every(time.Second), s.WithID("t"))
	assert.NoError(t, sch.RemoveTask(context.Background(), "t"))
	_, found, _ := store.mem.Load(context.Background(), "t")
	assert.False(t, found)
}

func TestRemoveTaskDeleteFailure(t *testing.T) {
	store := newTestStore()
	boom := errors.New("store down")
	store.set(func() { store.deleteErr = boom })
	sch := s.New(s.WithStateStore(store))
	removed := make(chan struct{}, 1)
	mustRegister(t, sch, okTask(newWindowLog()), every(time.Second), s.WithID("t"),
		s.WithRemovedCallback(func(ctx context.Context) { removed <- struct{}{} }))

	err := sch.RemoveTask(context.Background(), "t")
	assert.ErrorIs(t, err, boom)
	assert.NotErrorIs(t, err, s.ErrTaskNotFound)
	_, found := sch.Task("t")
	assert.False(t, found)
	select {
	case <-removed:
	case <-time.After(time.Second):
		t.Fatal("removed callback not called")
	}

	assert.ErrorIs(t, sch.RemoveTask(context.Background(), "t"), s.ErrTaskNotFound)
}

func TestReplacementContinuesFromSavedState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()

		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		synctest.Wait()
		info, _ := sch.Task("t")
		assert.Equal(t, 2, info.Count)
		time.Sleep(6 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.Len(t, runs, 3) {
			assert.Equal(t, windowRun{sec(20), sec(30), sec(30)}, runs[2])
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRedeployContinuesBackfill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "bf", CoveredUntil: w.t0.Add(-500 * time.Second)}, s.InvocationRecord{}))
		sch := s.New(s.WithStateStore(store))
		bf := []s.SchedulingOption{s.WithID("bf"), s.WithBackfill(), s.WithNotBefore(w.t0.Add(-1000 * time.Second))}
		mustRegister(t, sch, failTask(w), every(10*time.Second), bf...)
		mustRegister(t, sch, okTask(w), every(10*time.Second), bf...)
		assert.NoError(t, sch.Start(t.Context()))
		time.Sleep(time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.NotEmpty(t, runs) {
			assert.Equal(t, sec(-500), runs[0].start)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestOutcomeString(t *testing.T) {
	assert.Equal(t, "succeeded", s.OutcomeSucceeded.String())
	assert.Equal(t, "failed", s.OutcomeFailed.String())
	assert.Equal(t, "skipped", s.OutcomeSkipped.String())
	assert.Equal(t, "abandoned", s.OutcomeAbandoned.String())
	assert.Equal(t, "Outcome(7)", s.Outcome(7).String())
}

// blockingRecordStore blocks its first Record call, after announcing it, until release is closed.
type blockingRecordStore struct {
	*s.MemoryStateStore
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingRecordStore) Record(ctx context.Context, state s.TaskState, run s.InvocationRecord) error {
	b.once.Do(func() {
		close(b.entered)
		<-b.release
	})
	return b.MemoryStateStore.Record(ctx, state, run)
}

func TestWriteRacingARemovalDoesNotBringTheStateBack(t *testing.T) {
	store := &blockingRecordStore{
		MemoryStateStore: s.NewMemoryStateStore(),
		entered:          make(chan struct{}),
		release:          make(chan struct{}),
	}
	sch := s.New(s.WithStateStore(store))
	assert.NoError(t, sch.Start(context.Background()))
	assert.NoError(t, sch.RegisterTask(func(context.Context, *s.Invocation) error { return nil },
		s.Every(50*time.Millisecond), s.WithID("racing")))

	<-store.entered // the scheduler is writing the result of the task's first run

	removed := make(chan error, 1)
	go func() { removed <- sch.RemoveTask(context.Background(), "racing") }()
	time.Sleep(100 * time.Millisecond)

	close(store.release) // the blocked write now completes, possibly after the removal
	assert.NoError(t, <-removed)
	time.Sleep(100 * time.Millisecond)

	_, found, err := store.Load(context.Background(), "racing")
	assert.NoError(t, err)
	assert.False(t, found, "the removed task's state was written back")
	assert.NoError(t, sch.Stop(context.Background()))
}

func (ts *testStore) loadOffsets(origin time.Time) []time.Duration {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []time.Duration
	for _, at := range ts.loadTimes {
		out = append(out, at.Sub(origin))
	}
	return out
}

func TestFailedLoadIsRetriedWithoutARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "t", CoveredUntil: w.t0}, s.InvocationRecord{}))
		store.set(func() { store.loadErr = errors.New("store down") })

		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(5 * time.Second)
		synctest.Wait()
		assert.Empty(t, w.runs(), "no run while the load fails")
		info, _ := sch.Task("t")
		assert.True(t, info.NextRunTime.IsZero())

		store.set(func() { store.loadErr = nil })
		time.Sleep(30 * time.Second)
		synctest.Wait()
		runs := w.runs()
		if assert.NotEmpty(t, runs, "scheduled after the store recovered, without a Start or a registration") {
			assert.Equal(t, sec(0), runs[0].start, "from the saved covered-until point")
			assert.Equal(t, sec(10), runs[0].end)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailedLoadsBackOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		w := newWindowLog()
		store.set(func() { store.loadErr = errors.New("store down") })

		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(10 * time.Minute)
		synctest.Wait()

		offsets := store.loadOffsets(w.t0)
		want := []time.Duration{0, 1 * time.Second, 3 * time.Second, 7 * time.Second, 15 * time.Second, 31 * time.Second, 63 * time.Second, 123 * time.Second}
		if assert.GreaterOrEqual(t, len(offsets), len(want)) {
			assert.Equal(t, want, offsets[:len(want)])
			for i := len(want); i < len(offsets); i++ {
				assert.Equal(t, time.Minute, offsets[i]-offsets[i-1], "then once a minute")
			}
		}
		assert.Len(t, offsets, 15)
		assert.Empty(t, w.runs(), "the task never runs while its state cannot be loaded")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestLoadRetryIsCancelledByRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		store.set(func() { store.loadErr = errors.New("store down") })
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(2 * time.Second)
		synctest.Wait()
		before := store.loadCount()

		assert.NoError(t, sch.RemoveTask(context.Background(), "t"))
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		assert.Equal(t, before, store.loadCount(), "no load is attempted for a removed task")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestLoadRetryIsCancelledByStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		store.set(func() { store.loadErr = errors.New("store down") })
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(2 * time.Second)
		synctest.Wait()
		assert.NoError(t, sch.Stop(context.Background()))
		before := store.loadCount()

		time.Sleep(5 * time.Minute)
		synctest.Wait()
		assert.Equal(t, before, store.loadCount(), "no load is attempted while the scheduler is stopped")

		assert.NoError(t, sch.Start(t.Context()))
		synctest.Wait()
		assert.Greater(t, store.loadCount(), before, "the next start loads again")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFailedLoadsAreLoggedOnceAndRecoveryIsAnnounced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		store.set(func() { store.loadErr = errors.New("store down") })
		logs := &recordingHandler{level: slog.LevelDebug}
		sch := start(t, s.WithStateStore(store), s.WithLogger(slog.New(logs)))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(250 * time.Second) // 10 failed attempts
		synctest.Wait()
		assert.Equal(t, 10, store.loadCount())
		assert.Equal(t, 1, logs.count(slog.LevelError), "only the first failure of the series is an error")
		assert.Equal(t, 9, logs.countMessage(slog.LevelDebug, "Failed to load task state again"))

		store.set(func() { store.loadErr = nil })
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		assert.Equal(t, 1, logs.countMessage(slog.LevelInfo, "Task state loaded after failed attempts"))
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
