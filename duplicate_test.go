package crunner_test

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

// pauseHandler blocks the first "Task registered" record until released. RegisterTask logs it right after it
// has stored the task and before it checks whether the scheduler is running, which is the point at which a
// concurrent Start can see the task too.
type pauseHandler struct {
	reached chan struct{}
	release chan struct{}
	once    sync.Once
}

func (h *pauseHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *pauseHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "Task registered" {
		h.once.Do(func() {
			close(h.reached)
			<-h.release
		})
	}
	return nil
}
func (h *pauseHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *pauseHandler) WithGroup(string) slog.Handler      { return h }

func TestStartRacingARegistrationRunsEachWindowOnce(t *testing.T) {
	h := &pauseHandler{reached: make(chan struct{}), release: make(chan struct{})}
	sch := s.New(s.WithLogger(slog.New(h)))

	type window struct{ start, end time.Time }
	var mu sync.Mutex
	var runs []window
	started := make(chan struct{}, 16)
	unblock := make(chan struct{})

	registered := make(chan error, 1)
	go func() {
		registered <- sch.RegisterTask(func(ctx context.Context, inv *s.Invocation) error {
			mu.Lock()
			runs = append(runs, window{inv.Window().Start, inv.Window().End})
			mu.Unlock()
			started <- struct{}{}
			<-unblock
			return nil
		}, s.Every(100*time.Millisecond), s.WithID("racing"), s.WithMaxDrift(time.Minute))
	}()

	<-h.reached // the task is stored; the registration has not checked the scheduler's state yet
	assert.NoError(t, sch.Start(context.Background()))
	<-started // Start scheduled the task and its first run is executing

	close(h.release) // the registration now sends its own scheduling request
	assert.NoError(t, <-registered)
	time.Sleep(400 * time.Millisecond)
	close(unblock)
	time.Sleep(300 * time.Millisecond)
	assert.NoError(t, sch.Stop(context.Background()))

	mu.Lock()
	defer mu.Unlock()
	assert.NotEmpty(t, runs)
	for i := range runs {
		for j := i + 1; j < len(runs); j++ {
			assert.NotEqual(t, runs[i], runs[j], "a window ran twice")
		}
	}
}

func TestRestartAndReplacementScheduleEachTaskOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sch := s.New()
		assert.NoError(t, sch.Start(t.Context()))

		var mu sync.Mutex
		ends := map[string]map[time.Time]int{}
		task := func(name string) s.Task {
			return func(ctx context.Context, inv *s.Invocation) error {
				mu.Lock()
				defer mu.Unlock()
				if ends[name] == nil {
					ends[name] = map[time.Time]int{}
				}
				ends[name][inv.Window().End]++
				return nil
			}
		}
		for _, id := range []string{"a", "b"} {
			assert.NoError(t, sch.RegisterTask(task(id), s.Every(10*time.Second), s.WithID(id), s.WithMaxDrift(time.Minute)))
		}
		time.Sleep(25 * time.Second)
		synctest.Wait()

		assert.NoError(t, sch.Stop(context.Background()))
		assert.NoError(t, sch.Start(t.Context()))
		assert.NoError(t, sch.RegisterTask(task("replacement"), s.Every(10*time.Second), s.WithID("a"), s.WithMaxDrift(time.Minute)))
		time.Sleep(35 * time.Second)
		synctest.Wait()
		assert.NoError(t, sch.Stop(context.Background()))

		mu.Lock()
		defer mu.Unlock()
		for name, windows := range ends {
			assert.NotEmpty(t, windows, name)
			for end, n := range windows {
				assert.Equal(t, 1, n, "%s ran the window ending at %s %d times", name, end, n)
			}
		}
		assert.NotEmpty(t, ends["b"], "the other task runs again after the restart")
		assert.NotEmpty(t, ends["replacement"], "the replacement is scheduled")
	})
}
