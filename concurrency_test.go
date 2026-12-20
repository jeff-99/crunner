package crunner_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

type recorder struct {
	t0 time.Time
	mu sync.Mutex
	ev []string
	at map[string][]time.Duration
}

func newRecorder() *recorder {
	return &recorder{t0: time.Now(), at: map[string][]time.Duration{}}
}

func (r *recorder) record(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ev = append(r.ev, name)
	r.at[name] = append(r.at[name], time.Since(r.t0))
}

func (r *recorder) events() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.ev...)
}

func (r *recorder) times(name string) []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]time.Duration(nil), r.at[name]...)
}

// work records its start and holds its slot for d, ignoring cancellation unless d is negative.
func (r *recorder) work(name string, d time.Duration) s.Task {
	return func(ctx context.Context, inv *s.Invocation) error {
		r.record(name)
		if d < 0 {
			<-ctx.Done()
			return nil
		}
		time.Sleep(d)
		return nil
	}
}

// gate occupies the only slot from its first run (due at 5s) until the given offset from t0, so that runs
// that become due in between wait in the queue together. Its later runs return at once and are not recorded.
func gate(t *testing.T, sch *s.Scheduler, r *recorder, until time.Duration) {
	t.Helper()
	var first atomic.Bool
	mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
		if first.CompareAndSwap(false, true) {
			if until < 0 {
				<-ctx.Done()
			} else {
				time.Sleep(until - time.Since(r.t0))
			}
		}
		return nil
	}, every(5*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
}

func every(d time.Duration) s.Schedule { return s.Every(d) }

func mustRegister(t *testing.T, sch *s.Scheduler, task s.Task, schedule s.Schedule, opts ...s.SchedulingOption) {
	t.Helper()
	assert.NoError(t, sch.RegisterTask(task, schedule, opts...))
}

func start(t *testing.T, opts ...s.SchedulerOption) *s.Scheduler {
	t.Helper()
	sch := s.New(opts...)
	assert.NoError(t, sch.Start(t.Context()))
	return sch
}

func TestConcurrencyLimitCapsParallelRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t, s.WithMaxConcurrentRuns(2))
		var cur, peak atomic.Int32
		var total atomic.Int32
		task := func(ctx context.Context, inv *s.Invocation) error {
			n := cur.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			total.Add(1)
			time.Sleep(10 * time.Second)
			cur.Add(-1)
			return nil
		}
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			mustRegister(t, sch, task, every(time.Minute), s.WithID(id), s.WithMaxDrift(time.Hour))
		}

		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		assert.Equal(t, int32(2), cur.Load())
		assert.Equal(t, int32(2), total.Load())

		time.Sleep(10 * time.Second)
		synctest.Wait()
		assert.Equal(t, int32(4), total.Load())

		time.Sleep(10 * time.Second)
		synctest.Wait()
		assert.Equal(t, int32(5), total.Load())
		assert.Equal(t, int32(2), peak.Load())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestNoConcurrencyLimitByDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t)
		var cur atomic.Int32
		task := func(ctx context.Context, inv *s.Invocation) error {
			cur.Add(1)
			time.Sleep(10 * time.Second)
			return nil
		}
		for i := 0; i < 100; i++ {
			mustRegister(t, sch, task, every(time.Minute), s.WithID(string(rune('A'+i/26))+string(rune('a'+i%26))))
		}
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		assert.Equal(t, int32(100), cur.Load())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestFirstRunsTakeFreeSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		sch := start(t, s.WithMaxConcurrentRuns(3))
		for i := 0; i < 10; i++ {
			id := string(rune('a' + i))
			mustRegister(t, sch, r.work(id, 10*time.Second), every(time.Minute), s.WithID(id), s.WithPriority(i), s.WithMaxDrift(time.Hour))
		}
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		ev := r.events()
		assert.Len(t, ev, 3)
		for _, at := range ev {
			assert.Equal(t, time.Minute, r.times(at)[0])
		}

		// The other runs wait and start in ranked order as slots free up.
		time.Sleep(10 * time.Second)
		synctest.Wait()
		first := map[string]bool{}
		for _, id := range ev {
			first[id] = true
		}
		var want []string
		for i := 9; i >= 0 && len(want) < 3; i-- {
			if id := string(rune('a' + i)); !first[id] {
				want = append(want, id)
			}
		}
		assert.ElementsMatch(t, want, r.events()[3:])
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestQueueStartsHighestPriorityFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		sch := start(t, s.WithMaxConcurrentRuns(1))
		big := s.WithMaxDrift(time.Hour)
		gate(t, sch, r, 15*time.Second)
		mustRegister(t, sch, r.work("low", time.Second), every(10*time.Second), s.WithID("low"), big)
		mustRegister(t, sch, r.work("high", time.Second), every(10*time.Second), s.WithID("high"), s.WithPriority(10), big)
		mustRegister(t, sch, r.work("mid", time.Second), every(10*time.Second), s.WithID("mid"), s.WithPriority(5), big)

		time.Sleep(19 * time.Second)
		synctest.Wait()
		assert.Equal(t, []string{"high", "mid", "low"}, r.events())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestQueueStartsClosestToDriftLimitFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		sch := start(t, s.WithMaxConcurrentRuns(1))
		gate(t, sch, r, 13*time.Second)
		mustRegister(t, sch, r.work("relaxed", time.Second), every(10*time.Second), s.WithID("relaxed"), s.WithMaxDrift(20*time.Second))
		mustRegister(t, sch, r.work("urgent", time.Second), every(10*time.Second), s.WithID("urgent"), s.WithMaxDrift(5*time.Second))

		time.Sleep(16 * time.Second)
		synctest.Wait()
		assert.Equal(t, []string{"urgent", "relaxed"}, r.events())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

// invView is a copy of what an InvocationInfo reported, for assertions after the callback returned.
type invView struct {
	TaskID   string
	Window   s.Window
	Expected time.Time
	Started  time.Time
	Tags     map[string]string
	Stats    s.Stats
}

func view(i s.InvocationInfo) invView {
	return invView{i.TaskID(), i.Window(), i.ExpectedAt(), i.StartedAt(), i.Tags(), i.Stats()}
}

type skipRecord struct {
	mu    sync.Mutex
	metas []invView
}

func (k *skipRecord) cb() s.SchedulingOption {
	return s.WithSkipCallback(func(ctx context.Context, inv s.InvocationInfo) {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.metas = append(k.metas, view(inv))
	})
}

func (k *skipRecord) get() []invView {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]invView(nil), k.metas...)
}

func TestQueuedRunSkippedAfterWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		var skips skipRecord
		var metas sync.Map
		sch := start(t, s.WithMaxConcurrentRuns(1))
		gate(t, sch, r, 28*time.Second)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			r.record("t")
			metas.Store(len(r.times("t")), view(inv))
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second), skips.cb())

		time.Sleep(29 * time.Second)
		synctest.Wait()
		got := skips.get()
		if assert.Len(t, got, 1) {
			assert.Equal(t, r.t0, got[0].Window.Start)
			assert.Equal(t, r.t0.Add(10*time.Second), got[0].Window.End)
			assert.Equal(t, r.t0.Add(28*time.Second), got[0].Started)
		}
		assert.Empty(t, r.times("t"))

		time.Sleep(2 * time.Second)
		synctest.Wait()
		assert.Equal(t, []time.Duration{30 * time.Second}, r.times("t"))
		m, _ := metas.Load(1)
		assert.Equal(t, r.t0, m.(invView).Window.Start)
		assert.Equal(t, r.t0.Add(30*time.Second), m.(invView).Window.End)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestQueuedRunWithinDrift(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		var skips skipRecord
		var meta atomic.Pointer[invView]
		sch := start(t, s.WithMaxConcurrentRuns(1))
		gate(t, sch, r, 13*time.Second)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if meta.Load() == nil {
				v := view(inv)
				meta.Store(&v)
			}
			r.record("t")
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second), skips.cb())

		time.Sleep(14 * time.Second)
		synctest.Wait()
		assert.Equal(t, 13*time.Second, r.times("t")[0])
		m := meta.Load()
		assert.Equal(t, r.t0, m.Window.Start)
		assert.Equal(t, r.t0.Add(10*time.Second), m.Window.End)
		assert.Equal(t, r.t0.Add(13*time.Second), m.Started)
		assert.Empty(t, skips.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestStarvedTaskRunsEventually(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		var skips skipRecord
		sch := start(t, s.WithMaxConcurrentRuns(1))
		mustRegister(t, sch, r.work("g", 6*time.Second), every(10*time.Second), s.WithID("g"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		time.Sleep(5 * time.Second)
		mustRegister(t, sch, r.work("hi", time.Second), every(10*time.Second), s.WithID("hi"), s.WithPriority(3), s.WithMaxDrift(10*time.Second))
		mustRegister(t, sch, r.work("lo", time.Second), every(10*time.Second), s.WithID("lo"), s.WithMaxDrift(1500*time.Millisecond), skips.cb())

		time.Sleep(200 * time.Second)
		synctest.Wait()
		lo := r.times("lo")
		if assert.GreaterOrEqual(t, len(lo), 2) {
			// The first run only happens after 3 or 4 consecutive skips, and the boost resets after it runs.
			assert.GreaterOrEqual(t, lo[0], 40*time.Second)
			assert.LessOrEqual(t, lo[0], 50*time.Second)
			assert.GreaterOrEqual(t, lo[1]-lo[0], 40*time.Second)
		}
		assert.NotEmpty(t, skips.get())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBoostIsCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		var skips skipRecord
		sch := start(t, s.WithMaxConcurrentRuns(1))
		mustRegister(t, sch, r.work("g", 6*time.Second), every(10*time.Second), s.WithID("g"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		time.Sleep(5 * time.Second)
		mustRegister(t, sch, r.work("hi", time.Second), every(10*time.Second), s.WithID("hi"), s.WithPriority(8), s.WithMaxDrift(10*time.Second))
		mustRegister(t, sch, r.work("lo", time.Second), every(10*time.Second), s.WithID("lo"), s.WithMaxDrift(1500*time.Millisecond), skips.cb())

		time.Sleep(200 * time.Second)
		synctest.Wait()
		assert.Empty(t, r.times("lo"))
		assert.GreaterOrEqual(t, len(skips.get()), 8)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBackfillDoesNotMonopoliseSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		sch := start(t, s.WithMaxConcurrentRuns(1))
		mustRegister(t, sch, r.work("b", 7*time.Second), every(10*time.Second), s.WithID("b"),
			s.WithBackfill(), s.WithNotBefore(r.t0.Add(-1000*time.Second)), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, r.work("p", time.Second), every(20*time.Second), s.WithID("p"), s.WithPriority(10), s.WithMaxDrift(time.Hour))

		time.Sleep(25 * time.Second)
		synctest.Wait()
		ev := r.events()
		if assert.GreaterOrEqual(t, len(ev), 5) {
			assert.Equal(t, []string{"b", "b", "b", "p", "b"}, ev[:5])
		}
		assert.Equal(t, []time.Duration{21 * time.Second}, r.times("p"))
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSkipCallbackDoesNotTakeSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		release := make(chan struct{})
		var entered atomic.Bool
		sch := start(t, s.WithMaxConcurrentRuns(1))
		gate(t, sch, r, 28*time.Second)
		mustRegister(t, sch, r.work("t", time.Second), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
			s.WithSkipCallback(func(ctx context.Context, inv s.InvocationInfo) {
				entered.Store(true)
				<-release
			}))
		mustRegister(t, sch, r.work("u", time.Second), every(10*time.Second), s.WithID("u"), s.WithPriority(-1), s.WithMaxDrift(time.Hour))

		time.Sleep(29 * time.Second)
		synctest.Wait()
		assert.True(t, entered.Load())
		assert.Equal(t, 28*time.Second, r.times("u")[0])
		close(release)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestInspectQueuedRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		sch := start(t, s.WithMaxConcurrentRuns(1))
		gate(t, sch, r, 28*time.Second)
		mustRegister(t, sch, r.work("t", time.Second), every(10*time.Second), s.WithID("t"), s.WithPriority(4), s.WithMaxDrift(time.Hour))

		time.Sleep(15 * time.Second)
		synctest.Wait()
		info, ok := sch.Task("t")
		assert.True(t, ok)
		assert.Equal(t, s.StatusQueued, info.Status)
		assert.NotEqual(t, s.StatusRunning, info.Status)
		assert.Equal(t, 4, info.Priority)
		assert.Equal(t, r.t0, info.Window.Start)
		assert.Equal(t, r.t0.Add(10*time.Second), info.Window.End)
		assert.Equal(t, r.t0.Add(10*time.Second), info.NextRunTime)

		time.Sleep(14 * time.Second)
		synctest.Wait()
		info, _ = sch.Task("t")
		assert.NotEqual(t, s.StatusQueued, info.Status)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRemovedQueuedRunNeverExecutes(t *testing.T) {
	for _, replace := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r := newRecorder()
			sch := start(t, s.WithMaxConcurrentRuns(1))
			gate(t, sch, r, 28*time.Second)
			mustRegister(t, sch, r.work("old", time.Second), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(time.Hour))

			time.Sleep(15 * time.Second)
			synctest.Wait()
			if replace {
				mustRegister(t, sch, r.work("new", time.Second), every(time.Hour), s.WithID("t"))
			} else {
				assert.NoError(t, sch.RemoveTask(context.Background(), "t"))
			}

			time.Sleep(60 * time.Second)
			synctest.Wait()
			assert.Empty(t, r.times("old"))
			assert.Empty(t, r.times("new"))
			assert.NoError(t, sch.Stop(context.Background()))
		})
	}
}

func TestStopDropsQueuedRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		var skips skipRecord
		var successes, removed atomic.Int32
		var firstStart atomic.Pointer[time.Time]
		sch := start(t, s.WithMaxConcurrentRuns(1))
		gate(t, sch, r, -1)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			r.record("t")
			if firstStart.Load() == nil {
				ws := inv.Window().Start
				firstStart.Store(&ws)
			}
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second), skips.cb(),
			s.WithSuccessCallback(func(ctx context.Context, inv s.InvocationInfo) { successes.Add(1) }),
			s.WithRemovedCallback(func(ctx context.Context) { removed.Add(1) }))

		time.Sleep(15 * time.Second)
		synctest.Wait()
		info, _ := sch.Task("t")
		assert.Equal(t, s.StatusQueued, info.Status)

		assert.NoError(t, sch.Stop(context.Background()))
		synctest.Wait()
		assert.Empty(t, r.times("t"))
		assert.Empty(t, skips.get())
		assert.Zero(t, successes.Load())
		assert.Zero(t, removed.Load())
		info, _ = sch.Task("t")
		assert.NotEqual(t, s.StatusQueued, info.Status)
		assert.True(t, info.NextRunTime.IsZero())

		// The window stays uncovered: after a restart the run is skipped for drift and merged into the next one.
		time.Sleep(60 * time.Second)
		assert.NoError(t, sch.Start(t.Context()))
		time.Sleep(30 * time.Second)
		synctest.Wait()
		assert.Len(t, skips.get(), 1)
		if assert.NotEmpty(t, r.times("t")) {
			assert.Equal(t, r.t0, *firstStart.Load())
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestConcurrentLimitUnderRace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t, s.WithMaxConcurrentRuns(1))
		var wg sync.WaitGroup
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 20; i++ {
					id := string(rune('a' + (g+i)%5))
					_ = sch.RegisterTask(s.SimpleTask(func(ctx context.Context) error {
						time.Sleep(time.Second)
						return nil
					}), every(time.Second), s.WithID(id), s.WithPriority(i%3))
					if i%4 == 0 {
						_ = sch.RemoveTask(context.Background(), id)
					}
					time.Sleep(500 * time.Millisecond)
					_ = sch.ScheduledTasks()
				}
			}()
		}
		wg.Wait()
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
