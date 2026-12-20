package crunner_test

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	s "github.com/jeff-99/crunner"
)

// steppingSchedule advances by a configurable step per call, so that catching up over a long time takes
// as many calls as the time holds steps.
type steppingSchedule struct{ step *atomic.Int64 }

func (c steppingSchedule) Next(ctx context.Context, start time.Time, last *time.Time) (time.Time, error) {
	base := start
	if last != nil {
		base = *last
	}
	return base.Add(time.Duration(c.step.Load())), nil
}

// A task whose saved progress is an hour old, on a schedule with steps of a microsecond, needs billions of
// Next calls to catch up. A stop must not have to wait for them.
func TestStopDuringACatchUpDoesNotWaitForIt(t *testing.T) {
	var step atomic.Int64
	step.Store(int64(time.Microsecond))

	store := s.NewMemoryStateStore()
	hourAgo := time.Now().Add(-time.Hour)
	assert.NoError(t, store.Record(context.Background(), s.TaskState{TaskID: "catchup", CoveredUntil: hourAgo}, s.InvocationRecord{}))

	h := newOtel()
	logs := &recordingHandler{level: slog.LevelDebug}
	sch := s.New(h.options(s.WithStateStore(store), s.WithLogger(slog.New(logs)))...)
	assert.NoError(t, sch.Start(context.Background()))
	assert.NoError(t, sch.RegisterTask(func(context.Context, *s.Invocation) error { return nil },
		steppingSchedule{step: &step}, s.WithID("catchup")))
	time.Sleep(300 * time.Millisecond) // the catch-up is running on the main loop

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	began := time.Now()
	assert.NoError(t, sch.Stop(ctx), "Stop waited for the catch-up")
	assert.Less(t, time.Since(began), time.Second)

	// Ending a catch-up because the scheduler stopped is not a failure of the schedule.
	assert.Zero(t, logs.count(slog.LevelError), "no error is logged")
	for _, r := range h.logRecords() {
		assert.NotEqual(t, "Failed to get next run time from schedule", r.Body.Emit(), "no schedule failure is recorded")
	}

	// The next start schedules the task again. Now the schedule steps by ten minutes, so the catch-up is short.
	step.Store(int64(10 * time.Minute))
	assert.NoError(t, sch.Start(context.Background()))
	assert.Eventually(t, func() bool {
		info, ok := sch.Task("catchup")
		return ok && !info.NextRunTime.IsZero()
	}, 5*time.Second, 20*time.Millisecond, "the task is scheduled by the next start")
	assert.NoError(t, sch.Stop(context.Background()))
}
