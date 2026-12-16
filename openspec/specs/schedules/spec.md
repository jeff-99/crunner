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
The library SHALL provide an interval schedule whose next run is the reference time plus the interval, or the scheduling start plus the interval when there is no reference time.

#### Scenario: First interval run
- **WHEN** an interval task has not run yet
- **THEN** its next run is the scheduling start plus the interval

#### Scenario: Subsequent interval run
- **WHEN** an interval task has a previous window
- **THEN** its next run is that window's end plus the interval, regardless of when the previous run started

### Requirement: Cron schedule
The library SHALL provide a cron schedule built from a standard 5-field cron expression or, optionally, a 6-field expression with seconds, including `@` descriptors, evaluated in a given time zone. When no time zone is given (nil), the local time zone SHALL be used. Every next-run computation, including the first run of a task, SHALL evaluate the expression in that time zone. A `CRON_TZ=` or `TZ=` prefix in the expression SHALL take precedence over the given time zone.

#### Scenario: Valid expression
- **WHEN** a cron schedule is created from `*/5 * * * *`
- **THEN** the task runs at every minute divisible by five

#### Scenario: Seconds field
- **WHEN** a cron schedule is created with seconds enabled from `* * * * * *`
- **THEN** the task runs every second

#### Scenario: Invalid expression
- **WHEN** a cron schedule is created from an invalid expression
- **THEN** an error is returned

#### Scenario: Nil time zone
- **WHEN** a cron schedule is created with a nil time zone and its next run is computed with and without a last run time
- **THEN** no panic occurs and the next run is computed in the local time zone

#### Scenario: First run honours the time zone
- **WHEN** a cron schedule `0 9 * * *` is created with time zone `America/New_York` and its first next run is computed from 2026-01-01T12:00:00Z
- **THEN** the next run is 2026-01-01T09:00:00 America/New_York (14:00:00Z)

#### Scenario: Later runs honour the time zone
- **WHEN** the same schedule computes its next run after a last run at 2026-01-01T14:00:00Z
- **THEN** the next run is 2026-01-02T09:00:00 America/New_York

#### Scenario: Prefix overrides the time zone
- **WHEN** a cron schedule is created from `CRON_TZ=Asia/Tokyo 0 9 * * *` with time zone `America/New_York`
- **THEN** runs occur at 09:00 Asia/Tokyo

### Requirement: Schedule computation timeout
Each call that computes a task's next run time SHALL receive a context that is cancelled when the scheduler stops or after the scheduler's schedule timeout, which defaults to 1 minute. A schedule timeout of zero or less SHALL mean the context is only cancelled when the scheduler stops.

#### Scenario: Default schedule timeout
- **WHEN** a schedule's next-run computation is invoked on a scheduler without a schedule timeout option
- **THEN** its context has a deadline 1 minute in the future

#### Scenario: Custom schedule timeout exceeded
- **WHEN** the schedule timeout is 1 second and a custom schedule blocks until its context is done and then returns the context error
- **THEN** the error is logged and the task is not scheduled again

### Requirement: One-time schedule
The library SHALL provide a one-time schedule that triggers a task exactly once at a given time. It SHALL return that time when asked for a run after no reference time or after a reference time before it, and SHALL report that it has no further runs when the reference time is not before it. A zero time SHALL be rejected at registration.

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
