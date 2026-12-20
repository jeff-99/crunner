package crunner

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDuplicateSchedulingRequestIsIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := New()
		assert.NoError(t, sch.Start(t.Context()))

		var mu sync.Mutex
		runs := map[time.Time]int{}
		assert.NoError(t, sch.RegisterTask(func(ctx context.Context, inv *Invocation) error {
			mu.Lock()
			runs[inv.Window().End]++
			mu.Unlock()
			time.Sleep(3 * time.Second)
			return nil
		}, Every(10*time.Second), WithID("dup"), WithMaxDrift(time.Minute)))

		time.Sleep(11 * time.Second) // the first run, for the window ending at 10s, is executing
		synctest.Wait()
		value, ok := sch.tasks.Load("dup")
		assert.True(t, ok)
		sch.newTaskCh <- value.(*schedulingUnit) // the second request, as if Start had sent it too

		time.Sleep(45 * time.Second)
		synctest.Wait()
		assert.NoError(t, sch.Stop(context.Background()))

		mu.Lock()
		defer mu.Unlock()
		assert.NotEmpty(t, runs)
		for end, n := range runs {
			assert.Equal(t, 1, n, "the window ending at %s ran %d times", end, n)
		}
	})
}
