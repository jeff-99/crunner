# schedules Specification

## Purpose

Defines how the next run time of a task is computed, through a pluggable schedule abstraction and the built-in interval and cron schedules.

## Requirements

### Requirement: Pluggable schedules
The library SHALL accept any schedule that, given a scheduling start time and an optional reference time, returns the next run time or an error. The reference time SHALL be a previous point of the task's window sequence — normally the end of the task's previous trigger window — and never the actual start of a run. It is absent for the first window. A schedule that returns the exported no-more-runs sentinel error SHALL be treated as exhausted, not as failing (see Exhausted schedules).

#### Scenario: Custom schedule
- **WHEN** a task is registered with a user-defined schedule
- **THEN** the scheduler uses that schedule to compute each next run time

#### Scenario: Schedule error
- **WHEN** a schedule returns an error other than the no-more-runs sentinel while computing the next run
- **THEN** the error is logged and the task is not scheduled again

#### Scenario: Reference time is the previous window end
- **WHEN** a custom schedule is asked for the next run of a task whose previous window ended at T and whose run started at T+3s
- **THEN** the reference time passed to the schedule is T

### Requirement: Interval schedule
The library SHALL provide an interval schedule, constructed with `Every(interval)` and returned as the concrete `IntervalSchedule` type with the interval as an exported field, whose next run is the reference time plus the interval, or the scheduling start plus the interval when there is no reference time.

#### Scenario: First interval run
- **WHEN** an interval task has not run yet
- **THEN** its next run is the scheduling start plus the interval

#### Scenario: Subsequent interval run
- **WHEN** an interval task has a previous window
- **THEN** its next run is that window's end plus the interval, regardless of when the previous run started

#### Scenario: Constructor returns a concrete schedule
- **WHEN** `Every(10 * time.Second)` is called
- **THEN** the result is an `IntervalSchedule` whose `Interval` is 10 seconds, and it can be passed wherever a `Schedule` is accepted

#### Scenario: Changing the caller's copy after registration
- **WHEN** a task is registered with an interval schedule of 10 seconds and the caller then sets that value's interval to 1 second
- **THEN** the task keeps running every 10 seconds

### Requirement: Cron schedule
The library SHALL provide a cron schedule, constructed with `Cron(spec, options...)` and returned as the concrete `CronSchedule` type or an error. It is built from a standard 5-field cron expression or, with the seconds option, a 6-field expression with seconds, including `@` descriptors, and is evaluated in the time zone given by the location option. The schedule SHALL expose the expression, the location and the seconds setting it was built from as exported fields. When no location option is given, or it is nil, the local time zone SHALL be used. Every next-run computation, including the first run of a task, SHALL evaluate the expression in that time zone. A `CRON_TZ=` or `TZ=` prefix in the expression SHALL set the time zone when no location option is given. A prefix combined with a location option SHALL be rejected with an error. A prefix without a time zone name, or without an expression after it, SHALL be rejected with an error. An expression that can never match a time, such as 31 February, SHALL be rejected with an error. Computing the next run SHALL return an error, not the zero time, when no matching time exists.

#### Scenario: Valid expression
- **WHEN** a cron schedule is created from `*/5 * * * *`
- **THEN** the task runs at every minute divisible by five

#### Scenario: Seconds field
- **WHEN** a cron schedule is created with the seconds option from `* * * * * *`
- **THEN** the task runs every second

#### Scenario: Invalid expression
- **WHEN** a cron schedule is created from an invalid expression
- **THEN** an error is returned

#### Scenario: Six fields without seconds option
- **WHEN** a cron schedule is created from `* * * * * *` without the seconds option
- **THEN** an error is returned

#### Scenario: Fields can be read back
- **WHEN** a cron schedule is created from `0 9 * * *` with location `America/New_York` and the seconds option
- **THEN** its exported fields report the expression `0 9 * * *`, the location `America/New_York` and seconds enabled

#### Scenario: Nil time zone
- **WHEN** a cron schedule is created without a location option, or with a nil location, and its next run is computed with and without a last run time
- **THEN** no panic occurs and the next run is computed in the local time zone

#### Scenario: First run honours the time zone
- **WHEN** a cron schedule `0 9 * * *` is created with location `America/New_York` and its first next run is computed from 2026-01-01T12:00:00Z
- **THEN** the next run is 2026-01-01T09:00:00 America/New_York (14:00:00Z)

#### Scenario: Later runs honour the time zone
- **WHEN** the same schedule computes its next run after a last run at 2026-01-01T14:00:00Z
- **THEN** the next run is 2026-01-02T09:00:00 America/New_York

#### Scenario: Prefix overrides the time zone
- **WHEN** a cron schedule is created from `CRON_TZ=Asia/Tokyo 0 9 * * *` without a location option
- **THEN** runs occur at 09:00 Asia/Tokyo

#### Scenario: Prefix and location option conflict
- **WHEN** a cron schedule is created from `CRON_TZ=Asia/Tokyo 0 9 * * *` with location `America/New_York`
- **THEN** an error is returned and no schedule is created

#### Scenario: Prefix without an expression
- **WHEN** a cron schedule is created from `CRON_TZ=UTC`, from `TZ=UTC`, or from `CRON_TZ=UTC ` with only spaces after the prefix
- **THEN** an error is returned and nothing panics

#### Scenario: Prefix without a time zone name
- **WHEN** a cron schedule is created from `CRON_TZ= 0 9 * * *`
- **THEN** an error is returned

#### Scenario: Expression that never matches
- **WHEN** a cron schedule is created from `0 0 31 2 *`
- **THEN** an error is returned and no schedule is created

#### Scenario: Leap day is accepted
- **WHEN** a cron schedule is created from `0 0 29 2 *`
- **THEN** a schedule is returned and its next run is the next 29 February

### Requirement: Schedule computation timeout
Each call that computes a task's next run time SHALL receive a context that is cancelled when the scheduler stops or after the scheduler's schedule timeout, which defaults to 1 minute. A schedule timeout of zero or less SHALL mean the context is only cancelled when the scheduler stops.

#### Scenario: Default schedule timeout
- **WHEN** a schedule's next-run computation is invoked on a scheduler without a schedule timeout option
- **THEN** its context has a deadline 1 minute in the future

#### Scenario: Custom schedule timeout exceeded
- **WHEN** the schedule timeout is 1 second and a custom schedule blocks until its context is done and then returns the context error
- **THEN** the error is logged and the task is not scheduled again

### Requirement: One-time schedule
The library SHALL provide a one-time schedule, constructed with `At(t)` and returned as the concrete `OnceSchedule` type with the time as an exported field, that triggers a task exactly once at a given time. It SHALL return that time when asked for a run after no reference time or after a reference time before it, and SHALL report that it has no further runs when the reference time is not before it. A zero time SHALL be rejected at registration.

#### Scenario: Future time
- **WHEN** a task is registered with a one-time schedule for a time 10 seconds in the future
- **THEN** it runs once, 10 seconds later, and never again

#### Scenario: Window of the single run
- **WHEN** a one-time task without backfill runs
- **THEN** its window starts at the registration time and ends at the given time

#### Scenario: Window with backfill
- **WHEN** a one-time task with backfill and NotBefore runs
- **THEN** its window starts at NotBefore and ends at the given time

#### Scenario: Past time within drift
- **WHEN** a task is registered with a one-time schedule for a time 5 seconds in the past and MaxDrift is 30 seconds
- **THEN** it runs immediately, once, with an empty window that starts and ends at the given time

#### Scenario: Past time beyond drift
- **WHEN** a task is registered with a one-time schedule for a time one hour in the past and MaxDrift is 30 seconds
- **THEN** the run is skipped as for any late run, the skip callback is called once, and the task then completes

#### Scenario: Zero time
- **WHEN** a task is registered with a one-time schedule for the zero time
- **THEN** an error matching ErrInvalidSchedule is returned and no task is stored

### Requirement: Exhausted schedules
A schedule SHALL be able to signal that it has no further runs by returning a dedicated, exported sentinel error. The scheduler MUST treat this signal as normal completion, not as a failure.

#### Scenario: Custom schedule ends
- **WHEN** a user-defined schedule returns the no-more-runs sentinel error
- **THEN** no error is logged and the task is not scheduled again

#### Scenario: Other schedule errors unchanged
- **WHEN** a schedule returns any other error
- **THEN** the error is logged and the task is not scheduled again

### Requirement: Schedule implementations
A schedule's Next SHALL be deterministic for the same arguments and free of side effects, because the scheduler calls it repeatedly: for the next window, to catch up after a skip, and to find a retry's deadline. It SHALL return a time after the reference time or an error, SHALL tolerate being called again with the same or later arguments, and SHALL return promptly when its context is cancelled. The scheduler SHALL NOT call Next concurrently for one task, but MAY call it from different goroutines over the task's lifetime.

#### Scenario: Repeated calls give the same result
- **WHEN** a schedule's Next is called twice with the same arguments
- **THEN** both calls return the same time

#### Scenario: Schedule that does not advance
- **WHEN** a schedule returns a time that is not after the reference time while the scheduler is catching up
- **THEN** the scheduler treats it as an error, logs it and does not schedule the task

#### Scenario: Cancelled context
- **WHEN** a schedule's Next receives a context that has been cancelled because the scheduler was stopped
- **THEN** it returns promptly
