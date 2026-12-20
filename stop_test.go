package crunner_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	s "github.com/jeff-99/crunner"
)

// startStuckTask runs a scheduler with a task that ignores cancellation until release is closed.
func startStuckTask(t *testing.T) (*s.Scheduler, chan struct{}) {
	t.Helper()

	scheduler := s.New()
	started := make(chan struct{}, 1)
	release := make(chan struct{})

	require.NoError(t, scheduler.Start(t.Context()))
	require.NoError(t, scheduler.RegisterTask(
		s.SimpleTask(func(ctx context.Context) error {
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
			return nil
		}),
		s.Every(1*time.Second),
		s.WithID("stuck"),
	))

	tickXSeconds(1 * time.Second)
	<-started

	return scheduler, release
}

func TestStopBoundedByContext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		scheduler, release := startStuckTask(t)

		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancel()

		begin := time.Now()
		err := scheduler.Stop(ctx)

		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, 1*time.Second, time.Since(begin))

		close(release)
		assert.NoError(t, scheduler.Stop(context.Background()))
	})
}

func TestStartWhileDrainingAndIdleAfterwards(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		scheduler, release := startStuckTask(t)

		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancel()
		require.ErrorIs(t, scheduler.Stop(ctx), context.DeadlineExceeded)

		assert.Error(t, scheduler.Start(t.Context()), "Start must fail while a task is still draining")

		close(release)
		synctest.Wait()

		require.NoError(t, scheduler.Start(t.Context()))
		assert.NoError(t, scheduler.Stop(context.Background()))
	})
}

func TestSecondStopWaitsForDraining(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		scheduler, release := startStuckTask(t)

		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancel()
		require.ErrorIs(t, scheduler.Stop(ctx), context.DeadlineExceeded)

		result := make(chan error, 1)
		go func() {
			//nolint:staticcheck // a nil context must behave like context.Background()
			result <- scheduler.Stop(nil)
		}()

		synctest.Wait()
		select {
		case err := <-result:
			t.Fatalf("second Stop returned before the task did: %v", err)
		default:
		}

		close(release)
		assert.NoError(t, <-result)
	})
}

func TestSecondStopBoundedByItsOwnContext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		scheduler, release := startStuckTask(t)

		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancel()
		require.ErrorIs(t, scheduler.Stop(ctx), context.DeadlineExceeded)

		ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel2()
		err := scheduler.Stop(ctx2)
		assert.True(t, errors.Is(err, context.DeadlineExceeded))

		close(release)
		assert.NoError(t, scheduler.Stop(context.Background()))
	})
}

// blockingSchedule returns its first time at once and then blocks in Next for block, ignoring its context.
type blockingSchedule struct{ block time.Duration }

func (b blockingSchedule) Next(ctx context.Context, start time.Time, last *time.Time) (time.Time, error) {
	if last != nil {
		time.Sleep(b.block)
	}
	return start.Add(50 * time.Millisecond), nil
}

// startBlockedOnTheSchedule starts a scheduler whose main loop is, after the first run, stuck in Next.
func startBlockedOnTheSchedule(t *testing.T, block time.Duration) *s.Scheduler {
	t.Helper()
	sch := s.New()
	assert.NoError(t, sch.Start(context.Background()))
	assert.NoError(t, sch.RegisterTask(func(context.Context, *s.Invocation) error { return nil },
		blockingSchedule{block: block}, s.WithID("slow")))
	time.Sleep(250 * time.Millisecond) // the first run is done and Next is now blocking
	return sch
}

func TestStopHonoursItsContextWhileTheScheduleBlocks(t *testing.T) {
	sch := startBlockedOnTheSchedule(t, 2*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := sch.Stop(ctx)

	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(started), time.Second, "Stop returned long after its context ended")
	assert.NoError(t, sch.Stop(context.Background()), "the blocked schedule eventually returns and the scheduler becomes idle")
}

func TestStartAndSecondStopDoNotBlockOnADrainingStop(t *testing.T) {
	sch := startBlockedOnTheSchedule(t, 2*time.Second)

	first := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		first <- sch.Stop(ctx)
	}()
	time.Sleep(100 * time.Millisecond) // the first Stop is waiting for the blocked loop

	began := time.Now()
	assert.Error(t, sch.Start(context.Background()), "Start while a stop is draining")
	assert.Less(t, time.Since(began), 200*time.Millisecond, "Start must not wait for the drain")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began = time.Now()
	assert.ErrorIs(t, sch.Stop(ctx), context.DeadlineExceeded)
	assert.Less(t, time.Since(began), time.Second, "a second Stop returns when its own context ends")

	assert.NoError(t, <-first)
}

func TestTimedOutStopLeavesTheSchedulerStopping(t *testing.T) {
	sch := startBlockedOnTheSchedule(t, 2*time.Second)

	short, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	assert.ErrorIs(t, sch.Stop(short), context.DeadlineExceeded)

	// Still stopping: it cannot be started, and nothing is scheduled or run in the meantime.
	assert.Error(t, sch.Start(context.Background()))
	var ran atomic.Int32
	assert.NoError(t, sch.RegisterTask(func(context.Context, *s.Invocation) error {
		ran.Add(1)
		return nil
	}, s.Every(10*time.Millisecond), s.WithID("late")))
	time.Sleep(100 * time.Millisecond)
	assert.Zero(t, ran.Load(), "no task starts while the scheduler is stopping")

	// A second Stop with a longer context waits for the same shutdown and returns once it is idle.
	long, cancelLong := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelLong()
	assert.NoError(t, sch.Stop(long))

	assert.NoError(t, sch.Start(context.Background()), "idle again, so it can be started")
	assert.NoError(t, sch.Stop(context.Background()))
}
