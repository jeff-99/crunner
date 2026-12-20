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

func TestSnapshotsReadWhileRunsComplete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := start(t)
		var runs atomic.Int64
		ids := []string{"a", "b", "c"}
		for _, id := range ids {
			mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
				time.Sleep(3 * time.Millisecond)
				runs.Add(1)
				return nil
			}, every(10*time.Millisecond), s.WithID(id), s.WithMaxDrift(time.Second))
		}

		ctx, cancel := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		for r := 0; r < 4; r++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for ctx.Err() == nil {
					for _, id := range ids {
						info, ok := sch.Task(id)
						assert.True(t, ok)
						assert.Equal(t, id, info.ID)
					}
					_ = sch.ScheduledTasks()
					_ = sch.Health()
					time.Sleep(time.Millisecond)
				}
			}()
		}

		time.Sleep(2 * time.Second)
		cancel()
		wg.Wait()
		synctest.Wait()

		var counted int
		for _, info := range sch.ScheduledTasks() {
			counted += info.Count
		}
		completed := int(runs.Load()) // before Stop, which lets runs in flight finish unreported
		assert.NoError(t, sch.Stop(context.Background()))
		assert.Greater(t, counted, 100)
		assert.Equal(t, completed, counted, "run counts reflect every completed run")
	})
}
