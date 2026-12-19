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

	s "github.com/jeff-99/crunner"
	"github.com/stretchr/testify/assert"
)

type recordingHandler struct {
	mu      sync.Mutex
	level   slog.Level
	records []slog.Record
}

func (h *recordingHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= h.level }
func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r)
	return nil
}
func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingHandler) WithGroup(string) slog.Handler      { return h }

func (h *recordingHandler) snapshot() []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]slog.Record(nil), h.records...)
}

func (h *recordingHandler) count(level slog.Level) int {
	n := 0
	for _, r := range h.snapshot() {
		if r.Level == level {
			n++
		}
	}
	return n
}

func runOneTask(t *testing.T, opts ...s.SchedulerOption) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t, opts...)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("job"))
		time.Sleep(25 * time.Second)
		synctest.Wait()
		assert.NotEmpty(t, w.runs())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestNilLoggerDiscardsOutput(t *testing.T) {
	assert.NotPanics(t, func() { runOneTask(t, s.WithLogger(nil)) })
}

func TestCustomLoggerReceivesTaskAttribute(t *testing.T) {
	h := &recordingHandler{level: slog.LevelDebug}
	runOneTask(t, s.WithLogger(slog.New(h)))

	var tasks []string
	for _, r := range h.snapshot() {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "task" {
				tasks = append(tasks, a.Value.String())
			}
			return true
		})
	}
	assert.NotEmpty(t, tasks)
	assert.Contains(t, tasks, "job")
}

func TestNoPeriodicOutput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &recordingHandler{level: slog.LevelInfo}
		w := newWindowLog()
		sch := start(t, s.WithLogger(slog.New(h)))
		mustRegister(t, sch, okTask(w), every(250*time.Millisecond), s.WithID("fast"))
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Greater(t, len(w.runs()), 200)
		assert.NoError(t, sch.Stop(context.Background()))
		assert.Equal(t, []string{"INFO Scheduler started", "INFO Task registered", "INFO Scheduler stopped"}, h.messages(slog.LevelInfo))
	})
}

func TestRegisteringReplacingAndRemovingAreLoggedAtInfo(t *testing.T) {
	h := &recordingHandler{level: slog.LevelInfo}
	sch := s.New(s.WithLogger(slog.New(h)))
	task := func(context.Context, *s.Invocation) error { return nil }
	assert.NoError(t, sch.RegisterTask(task, every(time.Hour), s.WithID("a")))
	assert.NoError(t, sch.RegisterTask(task, every(time.Hour), s.WithID("a")))
	assert.NoError(t, sch.RemoveTask(context.Background(), "a"))
	assert.Equal(t, []string{"INFO Task registered", "INFO Task replaced", "INFO Task removed"}, h.messages(slog.LevelInfo))
}

func TestStartReportsHowManyTasksAreRegistered(t *testing.T) {
	h := &recordingHandler{level: slog.LevelInfo}
	sch := s.New(s.WithLogger(slog.New(h)))
	task := func(context.Context, *s.Invocation) error { return nil }
	for _, id := range []string{"a", "b"} {
		assert.NoError(t, sch.RegisterTask(task, every(time.Hour), s.WithID(id)))
	}
	assert.NoError(t, sch.Start(t.Context()))
	t.Cleanup(func() { _ = sch.Stop(context.Background()) })

	for _, r := range h.snapshot() {
		if r.Message == "Scheduler started" {
			r.Attrs(func(a slog.Attr) bool {
				if a.Key == "tasks" {
					assert.Equal(t, int64(2), a.Value.Int64())
				}
				return true
			})
		}
	}
}

func TestStartAndStopInTheWrongStateOnlyLogAtDebug(t *testing.T) {
	h := &recordingHandler{level: slog.LevelDebug}
	sch := s.New(s.WithLogger(slog.New(h)))
	assert.NoError(t, sch.Start(t.Context()))
	assert.Error(t, sch.Start(t.Context()))
	assert.NoError(t, sch.Stop(context.Background()))
	assert.NoError(t, sch.Stop(context.Background()))
	assert.Equal(t, []string{"INFO Scheduler started", "INFO Scheduler stopped"}, h.messages(slog.LevelInfo))
}

func TestTraceRecordsOnlyAtTraceLevel(t *testing.T) {
	assert.Equal(t, slog.Level(-8), s.LevelTrace)

	debug := &recordingHandler{level: slog.LevelDebug}
	runOneTask(t, s.WithLogger(slog.New(debug)))
	assert.Zero(t, debug.count(s.LevelTrace))
	assert.NotEmpty(t, debug.snapshot())

	trace := &recordingHandler{level: s.LevelTrace}
	runOneTask(t, s.WithLogger(slog.New(trace)))
	assert.NotZero(t, trace.count(s.LevelTrace))
}

func (h *recordingHandler) messages(minLevel slog.Level) []string {
	var out []string
	for _, r := range h.snapshot() {
		if r.Level >= minLevel {
			out = append(out, r.Level.String()+" "+r.Message)
		}
	}
	return out
}

func (h *recordingHandler) countMessage(level slog.Level, msg string) int {
	n := 0
	for _, r := range h.snapshot() {
		if r.Level == level && r.Message == msg {
			n++
		}
	}
	return n
}

func TestFailingTaskLogsItsStateChangesNotEveryRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &recordingHandler{level: slog.LevelDebug}
		sch := start(t, s.WithLogger(slog.New(h)))
		var runs atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if runs.Add(1) <= 5 {
				return errors.New("boom")
			}
			return nil
		}, every(250*time.Millisecond), s.WithID("flaky"), s.WithMaxDrift(time.Second))
		time.Sleep(3 * time.Second)
		synctest.Wait()

		assert.Equal(t, 1, h.countMessage(slog.LevelWarn, "Task started failing"))
		assert.Equal(t, 4, h.countMessage(slog.LevelDebug, "Task failed"), "the repeats are debug")
		assert.Equal(t, 1, h.countMessage(slog.LevelInfo, "Task recovered"))
		for _, r := range h.snapshot() {
			if r.Message == "Task recovered" {
				r.Attrs(func(a slog.Attr) bool {
					if a.Key == "failures" {
						assert.Equal(t, int64(5), a.Value.Int64())
					}
					return true
				})
			}
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestEveryPanicIsLoggedAsAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &recordingHandler{level: slog.LevelInfo}
		sch := start(t, s.WithLogger(slog.New(h)))
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error { panic("kaboom") },
			every(time.Second), s.WithID("bad"), s.WithMaxDrift(time.Minute))
		time.Sleep(3*time.Second + time.Millisecond)
		synctest.Wait()

		assert.Equal(t, 3, h.countMessage(slog.LevelError, "Task panicked"))
		assert.Zero(t, h.countMessage(slog.LevelWarn, "Task started failing"), "the panic error already reported it")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSkipStreakIsLoggedAsStateChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &recordingHandler{level: slog.LevelDebug}
		sch := start(t, s.WithLogger(slog.New(h)))
		slow := func(ctx context.Context, inv *s.Invocation) error {
			time.Sleep(25 * time.Second)
			return nil
		}
		mustRegister(t, sch, slow, every(10*time.Second), s.WithID("slow"), s.WithMaxDrift(time.Second))
		time.Sleep(41 * time.Second)
		synctest.Wait()

		const skipMsg = "Task run skipped due to excessive drift; its window is merged into the next run"
		assert.Equal(t, 1, h.countMessage(slog.LevelWarn, skipMsg), "the first skip of a streak is a warning")
		assert.Equal(t, 1, h.countMessage(slog.LevelInfo, "Task runs again after skips"))
		for _, r := range h.snapshot() {
			if r.Message == "Task runs again after skips" {
				r.Attrs(func(a slog.Attr) bool {
					if a.Key == "skipped" {
						assert.Equal(t, int64(1), a.Value.Int64())
					}
					return true
				})
			}
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetriedAttemptsAreNotLoggedAboveDebug(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &recordingHandler{level: slog.LevelDebug}
		sch := start(t, s.WithLogger(slog.New(h)))
		var runs atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if runs.Add(1) == 1 {
				return errors.New("transient")
			}
			return nil
		}, every(10*time.Second), s.WithID("retrying"), s.WithMaxDrift(5*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 2, InitialDelay: time.Second}))
		time.Sleep(15 * time.Second)
		synctest.Wait()

		assert.Equal(t, 1, h.countMessage(slog.LevelDebug, "Task attempt failed; retrying"))
		assert.Empty(t, h.messages(slog.LevelWarn), "a retried attempt is neither a failure nor a warning")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestBackfillStartAndCatchUpAreLoggedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &recordingHandler{level: slog.LevelInfo}
		sch := start(t, s.WithLogger(slog.New(h)))
		w := newWindowLog()
		from := time.Now().Add(-100 * time.Second)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("catchup"), s.WithNotBefore(from), s.WithBackfill())
		time.Sleep(15 * time.Second)
		synctest.Wait()

		assert.Greater(t, len(w.runs()), 10, "the backfill ran every missed window")
		assert.Equal(t, 1, h.countMessage(slog.LevelInfo, "Task backfilling"))
		assert.Equal(t, 1, h.countMessage(slog.LevelInfo, "Task caught up"))
		for _, r := range h.snapshot() {
			if r.Message == "Task backfilling" || r.Message == "Task caught up" {
				r.Attrs(func(a slog.Attr) bool {
					if a.Key == "from" {
						assert.True(t, from.Equal(a.Value.Time()), "%s from %s", r.Message, a.Value.Time())
					}
					return true
				})
			}
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
