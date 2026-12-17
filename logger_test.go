package crunner_test

import (
	"context"
	"log/slog"
	"sync"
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
		assert.Empty(t, h.snapshot())
		assert.NoError(t, sch.Stop(context.Background()))
	})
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
