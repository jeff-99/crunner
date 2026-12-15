package crunner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/robfig/cron/v3"
)

// Schedule computes the end of a task's next trigger window.
//
// schedulingStart is the start of the window being computed. lastRun is a previous point of the
// task's window sequence (normally the end of the previous window), or nil for the task's first
// window. It is never the time a run actually started, so windows stay on the schedule's grid.
// After a run is cancelled for drift, Next may be called several times in a row, each time with
// the previous result, until the returned time is in the future.
type Schedule interface {
	Next(ctx context.Context, schedulingStart time.Time, lastRun *time.Time) (time.Time, error)
}

// ErrNoMoreRuns is returned by a Schedule's Next to signal that it has no further runs. The scheduler
// treats it as normal completion, not as a failure: the task stops and is dropped from the scheduler, its
// saved state and run log are kept, and its completed callback is called with CompletedScheduleExhausted
// (see WithCompletedCallback). Any other error from Next is logged and leaves the task registered but not
// scheduled.
//
// The task completes only after its last window has run or been skipped. A schedule is asked again after
// a run that failed or was skipped for drift, so return ErrNoMoreRuns once the reference time shows that
// the last window was reached; a window that did not succeed is not covered and runs again after a
// restart or re-registration.
var ErrNoMoreRuns = errors.New("schedule has no more runs")

type cronSchedule struct {
	Spec     string
	Location *time.Location
	schedule cron.Schedule
}

func ParseCron(spec string, includeSeconds bool) (cron.Schedule, error) {
	parseOpts := cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor
	if includeSeconds {
		parseOpts = cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor
	}

	parser := cron.NewParser(parseOpts)
	schedule, err := parser.Parse(spec)
	if err != nil {
		return nil, fmt.Errorf("invalid cron spec: %w", err)
	}

	return schedule, nil
}

func WithCronSchedule(spec string, location *time.Location, includeSeconds bool) (cronSchedule, error) {
	schedule, err := ParseCron(spec, includeSeconds)
	if err != nil {
		return cronSchedule{}, err
	}

	if location == nil {
		location = time.Local
	}

	return cronSchedule{
		Spec:     spec,
		Location: location,
		schedule: schedule,
	}, nil
}

func (c cronSchedule) Next(ctx context.Context, now time.Time, lastRun *time.Time) (time.Time, error) {
	location := c.Location
	if location == nil {
		location = time.Local
	}

	base := now
	if lastRun != nil {
		base = *lastRun
	}

	return c.schedule.Next(base.In(location)), nil
}

func (c cronSchedule) validate() error {
	if c.schedule == nil {
		return fmt.Errorf("cron schedule is not initialised, use WithCronSchedule")
	}
	return nil
}

type intervalSchedule struct {
	Interval time.Duration
}

func (i intervalSchedule) Next(ctx context.Context, schedulingStart time.Time, lastRun *time.Time) (time.Time, error) {
	if lastRun == nil {
		return schedulingStart.Add(i.Interval), nil
	}

	return (*lastRun).Add(i.Interval), nil
}

func (i intervalSchedule) validate() error {
	if i.Interval <= 0 {
		return fmt.Errorf("interval must be positive, got %s", i.Interval)
	}
	return nil
}

// WithIntervalSchedule returns a schedule whose windows are interval long: the next window ends at
// the reference time (the previous window end) plus interval, or at the scheduling start plus
// interval for the first window.
func WithIntervalSchedule(interval time.Duration) intervalSchedule {
	return intervalSchedule{Interval: interval}
}

type oneTimeSchedule struct {
	at time.Time
}

func (o oneTimeSchedule) Next(ctx context.Context, schedulingStart time.Time, lastRun *time.Time) (time.Time, error) {
	if lastRun != nil && !lastRun.Before(o.at) {
		return time.Time{}, ErrNoMoreRuns
	}
	return o.at, nil
}

func (o oneTimeSchedule) validate() error {
	if o.at.IsZero() {
		return fmt.Errorf("one-time schedule needs a time, got the zero time")
	}
	return nil
}

// At returns a schedule that triggers exactly once, at t. The single run's window is [registration time, t),
// or [NotBefore, t) with backfill. A t that has already passed fires immediately and is subject to MaxDrift
// like any late run: within it, the run has an empty window [t, t) (without backfill); beyond it, the run is
// skipped and the skip callback is called. The task then completes (see ErrNoMoreRuns).
//
// The schedule is exhausted once the window ending at t is covered, so a task that succeeded completes
// again without a run when it is registered again, for example after a restart. A run that failed, or that
// was skipped, does not cover its window: it is not retried in the process, but runs again after a restart
// or re-registration. Registering At(t2) with t2 after t under the same ID runs a window [t, t2).
// A zero t is rejected at registration with ErrInvalidSchedule.
func At(t time.Time) Schedule {
	return oneTimeSchedule{at: t}
}
