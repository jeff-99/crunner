package crunner_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

func TestTagsAreVisibleAndCopied(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tags := map[string]string{"tenant_id": "t1"}
		var seen atomic.Pointer[invView]
		sch := start(t)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			v := view(inv)
			seen.Store(&v)
			got, ok := inv.Tag("tenant_id")
			assert.True(t, ok)
			assert.Equal(t, "t1", got)
			_, ok = inv.Tag("missing")
			assert.False(t, ok)
			inv.Tags()["tenant_id"] = "hacked"
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithTags(tags))
		tags["tenant_id"] = "changed-by-caller"

		time.Sleep(11 * time.Second)
		synctest.Wait()
		assert.Equal(t, map[string]string{"tenant_id": "t1"}, seen.Load().Tags)
		info, _ := sch.Task("t")
		assert.Equal(t, map[string]string{"tenant_id": "t1"}, info.Tags)

		info.Tags["tenant_id"] = "hacked"
		again, _ := sch.Task("t")
		assert.Equal(t, "t1", again.Tags["tenant_id"])
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestInvocationDescribesTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		t0 := time.Now()
		var mu sync.Mutex
		var views []invView
		var n atomic.Int32
		sch := start(t)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			mu.Lock()
			views = append(views, view(inv))
			mu.Unlock()
			if n.Add(1) == 2 {
				return errors.New("boom")
			}
			return nil
		}, every(10*time.Second), s.WithID("export"))

		time.Sleep(31 * time.Second)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if assert.GreaterOrEqual(t, len(views), 3) {
			assert.Equal(t, "export", views[0].TaskID)
			assert.Equal(t, s.Window{Start: t0, End: t0.Add(10 * time.Second)}, views[0].Window)
			assert.Equal(t, t0.Add(10*time.Second), views[0].Expected)
			assert.Equal(t, t0.Add(10*time.Second), views[0].Started)
			assert.Equal(t, 10*time.Second, views[0].Window.Duration())
			assert.Zero(t, views[0].Stats.Count)

			assert.Equal(t, 1, views[1].Stats.Count)
			assert.Equal(t, 1, views[1].Stats.Succeeded)

			// The failed second window is merged into the third.
			assert.Equal(t, s.Window{Start: t0.Add(10 * time.Second), End: t0.Add(30 * time.Second)}, views[2].Window)
			assert.Equal(t, 2, views[2].Stats.Count)
			assert.Equal(t, 1, views[2].Stats.Succeeded)
			assert.Equal(t, 1, views[2].Stats.Failed)
			assert.EqualError(t, views[2].Stats.LastError, "boom")
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func annotated(store *testStore, id string) []s.InvocationRecord {
	recs, _ := recordsOf(store, id)
	return recs
}

func TestAnnotationsAreRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		var n atomic.Int32
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			switch n.Add(1) {
			case 1:
				inv.Annotate("export_id", "x-1")
				inv.Annotate("export_id", "x-1b")
			case 2:
				inv.Annotate("export_id", "x-2")
				return errors.New("boom")
			case 3:
				inv.Annotate("export_id", "x-3")
				panic("kaboom")
			}
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithTags(map[string]string{"tenant_id": "t1"}))

		time.Sleep(45 * time.Second)
		synctest.Wait()
		recs := annotated(store, "t")
		if assert.GreaterOrEqual(t, len(recs), 4) {
			assert.Equal(t, map[string]string{"export_id": "x-1b"}, recs[0].Annotations, "a later value replaces an earlier one")
			assert.Equal(t, s.OutcomeSucceeded, recs[0].Outcome)
			assert.Equal(t, map[string]string{"export_id": "x-2"}, recs[1].Annotations, "kept on failure")
			assert.Equal(t, s.OutcomeFailed, recs[1].Outcome)
			assert.Equal(t, map[string]string{"export_id": "x-3"}, recs[2].Annotations, "kept on panic")
			assert.Empty(t, recs[3].Annotations, "the next invocation starts empty")
			for _, r := range recs {
				assert.Equal(t, map[string]string{"tenant_id": "t1"}, r.Tags)
			}
		}
		_, states := recordsOf(store, "t")
		if assert.NotEmpty(t, states) {
			assert.Equal(t, map[string]string{"tenant_id": "t1"}, states[0].Tags)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestConcurrentAnnotations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		sch := start(t, s.WithStateStore(store))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			var wg sync.WaitGroup
			for i := 0; i < 10; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					inv.Annotate(fmt.Sprintf("k%d", i), "v")
				}()
			}
			wg.Wait()
			return nil
		}, every(10*time.Second), s.WithID("t"))

		time.Sleep(11 * time.Second)
		synctest.Wait()
		recs := annotated(store, "t")
		if assert.NotEmpty(t, recs) {
			assert.Len(t, recs[0].Annotations, 10)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestAnnotationsAfterTheTaskReturnedAreIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newTestStore()
		late := make(chan struct{})
		var lingering sync.WaitGroup
		sch := start(t, s.WithStateStore(store))
		var first atomic.Bool
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			inv.Annotate("during", "x")
			if first.CompareAndSwap(false, true) {
				lingering.Add(1)
				go func() {
					defer lingering.Done()
					<-late
					inv.Annotate("lingering", "x")
				}()
			}
			return nil
		}, every(10*time.Second), s.WithID("t"),
			s.WithSuccessCallback(func(ctx context.Context, inv s.InvocationInfo) {
				if i, ok := inv.(*s.Invocation); ok {
					i.Annotate("from_callback", "x")
				}
			}))

		time.Sleep(11 * time.Second)
		synctest.Wait()
		close(late)
		lingering.Wait()
		synctest.Wait()
		recs := annotated(store, "t")
		if assert.NotEmpty(t, recs) {
			assert.Equal(t, map[string]string{"during": "x"}, recs[0].Annotations)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestCallbacksReceiveTheInvocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		t0 := time.Now()
		var mu sync.Mutex
		var errView, okView, skipView *invView
		var gotErr error
		var gate atomic.Int32
		sch := start(t, s.WithMaxConcurrentRuns(1))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if gate.Add(1) == 1 {
				time.Sleep(20 * time.Second)
			}
			return nil
		}, every(5*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		tags := map[string]string{"tenant_id": "t1"}
		var n atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if n.Add(1) == 1 {
				return errors.New("boom")
			}
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(3*time.Second), s.WithTags(tags),
			s.WithErrorCallback(func(ctx context.Context, inv s.InvocationInfo, err error) {
				mu.Lock()
				defer mu.Unlock()
				v := view(inv)
				errView, gotErr = &v, err
			}),
			s.WithSuccessCallback(func(ctx context.Context, inv s.InvocationInfo) {
				mu.Lock()
				defer mu.Unlock()
				v := view(inv)
				okView = &v
			}),
			s.WithSkipCallback(func(ctx context.Context, inv s.InvocationInfo) {
				mu.Lock()
				defer mu.Unlock()
				v := view(inv)
				skipView = &v
			}))

		time.Sleep(60 * time.Second)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if assert.NotNil(t, skipView, "the first window waited behind the gate") {
			assert.Equal(t, "t", skipView.TaskID)
			assert.Equal(t, s.Window{Start: t0, End: t0.Add(10 * time.Second)}, skipView.Window)
			assert.Equal(t, t0.Add(10*time.Second), skipView.Expected)
			assert.Equal(t, t0.Add(25*time.Second), skipView.Started)
			assert.Equal(t, tags, skipView.Tags)
		}
		if assert.NotNil(t, errView) {
			assert.EqualError(t, gotErr, "boom")
			assert.Equal(t, map[string]string{"tenant_id": "t1"}, errView.Tags)
			assert.Equal(t, "t", errView.TaskID)
		}
		assert.NotNil(t, okView)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
