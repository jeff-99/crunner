package crunner_test

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

// This is the recipe from docs/testing.md: a task that runs every 24 hours is tested in no real time, with
// testing/synctest, which gives the test a fake clock.
func TestRecipeDailyExportCoversEveryWindowOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := s.New()

		var mu sync.Mutex
		var windows []s.Window
		err := scheduler.RegisterTask(
			func(ctx context.Context, inv *s.Invocation) error {
				mu.Lock()
				defer mu.Unlock()
				windows = append(windows, inv.Window())
				return nil
			},
			s.Every(24*time.Hour),
			s.WithID("daily-export"),
			s.WithMaxDrift(time.Hour),
		)
		assert.NoError(t, err)
		assert.NoError(t, scheduler.Start(t.Context()))

		time.Sleep(3*24*time.Hour + time.Minute) // instant: the clock only advances when every goroutine is blocked
		synctest.Wait()                          // let the scheduler finish what it is doing
		assert.NoError(t, scheduler.Stop(context.Background()))

		mu.Lock()
		defer mu.Unlock()
		if assert.Len(t, windows, 3) {
			for i, w := range windows {
				assert.Equal(t, 24*time.Hour, w.Duration(), "window %d", i)
				if i > 0 {
					assert.Equal(t, windows[i-1].End, w.Start, "windows are contiguous")
				}
			}
		}
	})
}
