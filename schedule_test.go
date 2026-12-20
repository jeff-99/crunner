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

func TestCronScheduleEverySecondWithLastRun(t *testing.T) {
	schedule, err := s.Cron("* * * * * *", s.WithLocation(time.UTC), s.WithSeconds())
	assert.NoError(t, err)

	now := time.Now().UTC()
	lastRun := now.Add(-time.Second)
	next, err := schedule.Next(context.Background(), now, &lastRun)
	assert.NoError(t, err)

	assert.LessOrEqual(t, next.Sub(now), 1*time.Millisecond)

}

func TestCronScheduleEverySecond(t *testing.T) {
	schedule, err := s.Cron("* * * * * *", s.WithLocation(time.UTC), s.WithSeconds())
	assert.NoError(t, err)

	now := time.Now().UTC()
	next, err := schedule.Next(context.Background(), now, nil)
	assert.NoError(t, err)

	assert.LessOrEqual(t, next.Sub(now), 1*time.Second)

}

func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	assert.NoError(t, err)
	return loc
}

func TestCronScheduleNilLocationDefaultsToLocal(t *testing.T) {
	schedule, err := s.Cron("0 9 * * *")
	assert.NoError(t, err)
	assert.Same(t, time.Local, schedule.Location)

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	lastRun := now.Add(-time.Hour)
	assert.NotPanics(t, func() {
		_, err := schedule.Next(context.Background(), now, nil)
		assert.NoError(t, err)
		_, err = schedule.Next(context.Background(), now, &lastRun)
		assert.NoError(t, err)
	})
}

func TestCronScheduleFirstRunHonoursLocation(t *testing.T) {
	ny := mustLocation(t, "America/New_York")
	schedule, err := s.Cron("0 9 * * *", s.WithLocation(ny))
	assert.NoError(t, err)

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	next, err := schedule.Next(context.Background(), now, nil)
	assert.NoError(t, err)

	assert.True(t, time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC).Equal(next), "got %s", next)
	assert.Equal(t, ny.String(), next.Location().String())
}

func TestCronScheduleLaterRunHonoursLocation(t *testing.T) {
	ny := mustLocation(t, "America/New_York")
	schedule, err := s.Cron("0 9 * * *", s.WithLocation(ny))
	assert.NoError(t, err)

	now := time.Date(2026, 1, 1, 15, 0, 0, 0, time.UTC)
	lastRun := time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC)
	next, err := schedule.Next(context.Background(), now, &lastRun)
	assert.NoError(t, err)

	assert.True(t, time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC).Equal(next), "got %s", next)
}

func TestCronScheduleNilLocationOptionDefaultsToLocal(t *testing.T) {
	schedule, err := s.Cron("0 9 * * *", s.WithLocation(nil))
	assert.NoError(t, err)
	assert.Same(t, time.Local, schedule.Location)
}

func TestCronScheduleTZPrefixOverridesLocation(t *testing.T) {
	schedule, err := s.Cron("CRON_TZ=Asia/Tokyo 0 9 * * *")
	assert.NoError(t, err)
	assert.Equal(t, "Asia/Tokyo", schedule.Location.String())

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	next, err := schedule.Next(context.Background(), now, nil)
	assert.NoError(t, err)

	// 09:00 Tokyo (UTC+9) is 00:00Z, so the next one after 12:00Z on 1 January is 2 January.
	assert.True(t, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC).Equal(next), "got %s", next)
}

func TestCronScheduleTZPrefixConflictsWithLocation(t *testing.T) {
	ny := mustLocation(t, "America/New_York")
	for _, spec := range []string{"CRON_TZ=Asia/Tokyo 0 9 * * *", "TZ=Asia/Tokyo 0 9 * * *"} {
		_, err := s.Cron(spec, s.WithLocation(ny))
		assert.Error(t, err, spec)
		_, err = s.Cron(spec, s.WithLocation(nil))
		assert.Error(t, err, "%s with a nil location", spec)
	}
}

func TestCronScheduleSixFieldsNeedSeconds(t *testing.T) {
	_, err := s.Cron("* * * * * *")
	assert.Error(t, err)
}

func TestCronScheduleInvalidExpression(t *testing.T) {
	_, err := s.Cron("not a cron spec")
	assert.Error(t, err)
}

func TestCronScheduleFieldsReadBack(t *testing.T) {
	ny := mustLocation(t, "America/New_York")
	schedule, err := s.Cron("0 9 * * * *", s.WithLocation(ny), s.WithSeconds())
	assert.NoError(t, err)
	assert.Equal(t, "0 9 * * * *", schedule.Spec)
	assert.Same(t, ny, schedule.Location)
	assert.True(t, schedule.Seconds)
}

func TestScheduleConstructorsReturnConcreteTypes(t *testing.T) {
	interval := s.Every(10 * time.Second)
	assert.Equal(t, 10*time.Second, interval.Interval)
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	assert.Equal(t, at, s.At(at).At)

	var _ s.Schedule = interval
	var _ s.Schedule = s.At(at)
	var _ s.Schedule = s.CronSchedule{}
}

func TestIntervalScheduleCopyIsIndependentOfTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		schedule := s.Every(10 * time.Second)
		mustRegister(t, sch, okTask(w), schedule, s.WithID("copy"))
		schedule.Interval = time.Second

		time.Sleep(35 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 3)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestZeroCronScheduleIsRejected(t *testing.T) {
	sch := s.New()
	err := sch.RegisterTask(func(context.Context, *s.Invocation) error { return nil }, s.CronSchedule{Spec: "* * * * *"})
	assert.ErrorIs(t, err, s.ErrInvalidSchedule)
	assert.Empty(t, sch.ScheduledTasks())
}

func TestZeroCronScheduleNextReturnsError(t *testing.T) {
	assert.NotPanics(t, func() {
		_, err := s.CronSchedule{}.Next(context.Background(), time.Now(), nil)
		assert.Error(t, err)
	})
}

func TestCronTaskFirstTriggerWindowHonoursLocation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ny := mustLocation(t, "America/New_York")
		schedule, err := s.Cron("0 9 * * *", s.WithLocation(ny))
		assert.NoError(t, err)

		start := time.Now() // synctest epoch: 2000-01-01T00:00:00Z
		scheduler := s.New()
		var mu sync.Mutex
		var windowEnd time.Time
		runs := 0

		assert.NoError(t, scheduler.Start(t.Context()))
		assert.NoError(t, scheduler.RegisterTask(
			func(ctx context.Context, inv *s.Invocation) error {
				mu.Lock()
				defer mu.Unlock()
				runs++
				windowEnd = inv.Window().End
				return nil
			},
			schedule,
			s.WithID("cron-ny"),
		))

		time.Sleep(14*time.Hour + time.Second)
		synctest.Wait()
		scheduler.Stop(context.Background())

		mu.Lock()
		defer mu.Unlock()
		assert.Equal(t, 1, runs)
		assert.True(t, start.Add(14*time.Hour).Equal(windowEnd), "window end %s, want 14:00Z (09:00 New York)", windowEnd)
	})
}

func TestOneTimeScheduleNext(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	schedule := s.At(at)
	start := at.Add(-time.Hour)
	before, same, after := at.Add(-time.Minute), at, at.Add(time.Minute)

	next, err := schedule.Next(context.Background(), start, nil)
	assert.NoError(t, err)
	assert.Equal(t, at, next)

	next, err = schedule.Next(context.Background(), start, &before)
	assert.NoError(t, err)
	assert.Equal(t, at, next)

	for _, ref := range []time.Time{same, after} {
		_, err = schedule.Next(context.Background(), start, &ref)
		assert.ErrorIs(t, err, s.ErrNoMoreRuns)
	}
}

func TestOneTimeScheduleZeroTimeIsRejected(t *testing.T) {
	sch := s.New()
	err := sch.RegisterTask(func(context.Context, *s.Invocation) error { return nil }, s.At(time.Time{}))
	assert.ErrorIs(t, err, s.ErrInvalidSchedule)
	assert.Empty(t, sch.ScheduledTasks())
}

func TestCronPrefixWithoutAnExpressionIsAnErrorNotAPanic(t *testing.T) {
	for _, spec := range []string{"CRON_TZ=UTC", "TZ=UTC", "CRON_TZ=UTC   ", "TZ=UTC ", "CRON_TZ=", "TZ="} {
		assert.NotPanics(t, func() {
			_, err := s.Cron(spec)
			assert.Error(t, err, "%q", spec)
		}, "%q", spec)
	}
}

func TestCronPrefixWithoutATimeZoneName(t *testing.T) {
	_, err := s.Cron("CRON_TZ= 0 9 * * *")
	assert.Error(t, err)
	_, err = s.Cron("TZ= 0 9 * * *")
	assert.Error(t, err)
}

func TestCronExpressionThatNeverMatchesIsRejected(t *testing.T) {
	for _, spec := range []string{"0 0 31 2 *", "0 0 30 2 *", "0 0 31 4 *"} {
		_, err := s.Cron(spec)
		assert.Error(t, err, "%q", spec)
	}
	_, err := s.Cron("CRON_TZ=Asia/Tokyo 0 0 31 2 *")
	assert.Error(t, err, "also with a time zone prefix")
}

func TestCronLeapDayIsAccepted(t *testing.T) {
	schedule, err := s.Cron("0 0 29 2 *", s.WithLocation(time.UTC))
	assert.NoError(t, err)

	next, err := schedule.Next(context.Background(), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), nil)
	assert.NoError(t, err)
	assert.True(t, time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC).Equal(next), "got %s", next)
}
