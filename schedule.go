package crunner

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
//
// The scheduler calls Next repeatedly: for the next window, to step through missed points after a skip, and
// to find the deadline of a retry. It never calls it concurrently for one task, but may call it from
// different goroutines over the task's life. An implementation must therefore be deterministic and free of
// side effects, so that the same arguments give the same result, and must return a time after the
// reference time, or an error. A time that is not after it is reported as an error and the task is not
// scheduled; ErrNoMoreRuns ends the schedule normally.
//
// Next runs on the scheduler's main loop and receives a context that is cancelled when the scheduler
// stops and, if a schedule timeout is set, after that timeout. An implementation must return promptly when
// the context is cancelled. A call that does not return keeps the main loop busy, so Stop returns an
// error when its own context ends, and the scheduler only becomes idle again once the call has returned.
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

// CronOption configures a cron schedule; see Cron.
type CronOption func(*cronConfig)

type cronConfig struct {
	location    *time.Location
	locationSet bool
	seconds     bool
}

// WithLocation sets the time zone in which the cron expression is evaluated. A nil location means the
// local time zone, which is also the default without this option. It cannot be combined with a CRON_TZ=
// or TZ= prefix in the expression.
func WithLocation(loc *time.Location) CronOption {
	return func(c *cronConfig) {
		c.location = loc
		c.locationSet = true
	}
}

// WithSeconds makes the cron expression take six fields, the first being seconds.
func WithSeconds() CronOption {
	return func(c *cronConfig) {
		c.seconds = true
	}
}

// CronSchedule is a schedule built from a cron expression; build one with Cron. Its exported fields
// report what it was built from. Changing them does not re-parse the expression: build a new schedule
// with Cron instead. A CronSchedule that was not built by Cron is rejected at registration.
type CronSchedule struct {
	// Spec is the cron expression, including any CRON_TZ= or TZ= prefix.
	Spec string
	// Location is the time zone the expression is evaluated in: the one from WithLocation or from the
	// expression's prefix, or the local time zone.
	Location *time.Location
	// Seconds reports whether the expression has a leading seconds field (see WithSeconds).
	Seconds bool

	parsed cron.Schedule
}

// Cron returns a schedule that triggers on a standard 5-field cron expression, including @ descriptors
// such as @daily, or on a 6-field expression with seconds when WithSeconds is given. The expression is
// evaluated in the time zone set with WithLocation, or in the one named by a CRON_TZ= or TZ= prefix in
// the expression, or else in the local time zone. Every next run, including the first, is computed in
// that time zone. A prefix combined with WithLocation is an error, as is an invalid expression, a prefix
// without a time zone or without an expression after it, and an expression that can never match a time,
// such as 31 February.
//
// The expression is searched five years ahead, so a leap-day expression is accepted at any time except in
// the years 2096 to 2099, since 2100 is not a leap year and no 29 February is then within five years.
func Cron(spec string, opts ...CronOption) (CronSchedule, error) {
	var cfg cronConfig
	for _, opt := range opts {
		opt(&cfg)
	}

	location := cfg.location
	if location == nil {
		location = time.Local
	}
	if prefixZone, ok := cronTimeZonePrefix(spec); ok {
		if err := checkCronPrefix(spec, prefixZone); err != nil {
			return CronSchedule{}, err
		}
		if cfg.locationSet {
			return CronSchedule{}, fmt.Errorf("invalid cron spec: time zone prefix %q conflicts with WithLocation(%s)", prefixZone, location)
		}
		loc, err := time.LoadLocation(prefixZone)
		if err != nil {
			return CronSchedule{}, fmt.Errorf("invalid cron spec: %w", err)
		}
		location = loc
	}

	parsed, err := parseCron(spec, cfg.seconds)
	if err != nil {
		return CronSchedule{}, err
	}
	if parsed.Next(time.Now().In(location)).IsZero() {
		return CronSchedule{}, fmt.Errorf("invalid cron spec: %q never matches a time", spec)
	}
	return CronSchedule{Spec: spec, Location: location, Seconds: cfg.seconds, parsed: parsed}, nil
}

// checkCronPrefix rejects a time zone prefix that has no zone name or no expression after it. The parser
// cannot handle such a spec: it looks for the space after the prefix and panics when there is none.
func checkCronPrefix(spec, zone string) error {
	if zone == "" {
		return fmt.Errorf("invalid cron spec: %q has a time zone prefix without a time zone", spec)
	}
	_, expression, found := strings.Cut(strings.TrimSpace(spec), " ")
	if !found || strings.TrimSpace(expression) == "" {
		return fmt.Errorf("invalid cron spec: %q has a time zone prefix but no expression after it", spec)
	}
	return nil
}

// cronTimeZonePrefix returns the time zone named by a leading CRON_TZ= or TZ= in spec.
func cronTimeZonePrefix(spec string) (string, bool) {
	spec = strings.TrimSpace(spec)
	for _, prefix := range []string{"CRON_TZ=", "TZ="} {
		if rest, ok := strings.CutPrefix(spec, prefix); ok {
			zone, _, _ := strings.Cut(rest, " ")
			return zone, true
		}
	}
	return "", false
}

func parseCron(spec string, includeSeconds bool) (cron.Schedule, error) {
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

// Next returns the first time after the reference time (lastRun, or schedulingStart for the first window)
// that matches the expression.
func (c CronSchedule) Next(ctx context.Context, schedulingStart time.Time, lastRun *time.Time) (time.Time, error) {
	if c.parsed == nil {
		return time.Time{}, errors.New("cron schedule is not initialised, use Cron")
	}
	location := c.Location
	if location == nil {
		location = time.Local
	}

	base := schedulingStart
	if lastRun != nil {
		base = *lastRun
	}

	next := c.parsed.Next(base.In(location))
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron schedule %q has no matching time after %s", c.Spec, base.Format(time.RFC3339))
	}
	return next, nil
}

func (c CronSchedule) validate() error {
	if c.parsed == nil {
		return fmt.Errorf("cron schedule is not initialised, use Cron")
	}
	return nil
}

// IntervalSchedule is a schedule whose windows are Interval long; build one with Every.
type IntervalSchedule struct {
	// Interval is the length of every window. It must be positive.
	Interval time.Duration
}

// Next returns the reference time (lastRun, or schedulingStart for the first window) plus the interval.
func (i IntervalSchedule) Next(ctx context.Context, schedulingStart time.Time, lastRun *time.Time) (time.Time, error) {
	if lastRun == nil {
		return schedulingStart.Add(i.Interval), nil
	}

	return (*lastRun).Add(i.Interval), nil
}

func (i IntervalSchedule) validate() error {
	if i.Interval <= 0 {
		return fmt.Errorf("interval must be positive, got %s", i.Interval)
	}
	return nil
}

// Every returns a schedule whose windows are interval long: the next window ends at the reference time
// (the previous window end) plus interval, or at the scheduling start plus interval for the first window.
// A non-positive interval is rejected at registration with ErrInvalidSchedule.
func Every(interval time.Duration) IntervalSchedule {
	return IntervalSchedule{Interval: interval}
}

// OnceSchedule is a schedule that triggers exactly once, at At; build one with At.
type OnceSchedule struct {
	// At is the end of the single window. It must not be the zero time.
	At time.Time
}

// Next returns At, or ErrNoMoreRuns once the reference time has reached it.
func (o OnceSchedule) Next(ctx context.Context, schedulingStart time.Time, lastRun *time.Time) (time.Time, error) {
	if lastRun != nil && !lastRun.Before(o.At) {
		return time.Time{}, ErrNoMoreRuns
	}
	return o.At, nil
}

func (o OnceSchedule) validate() error {
	if o.At.IsZero() {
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
func At(t time.Time) OnceSchedule {
	return OnceSchedule{At: t}
}
