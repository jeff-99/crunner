## MODIFIED Requirements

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
The library SHALL provide a cron schedule, constructed with `Cron(spec, options...)` and returned as the concrete `CronSchedule` type or an error. It is built from a standard 5-field cron expression or, with the seconds option, a 6-field expression with seconds, including `@` descriptors, and is evaluated in the time zone given by the location option. The schedule SHALL expose the expression, the location and the seconds setting it was built from as exported fields. When no location option is given, or it is nil, the local time zone SHALL be used. Every next-run computation, including the first run of a task, SHALL evaluate the expression in that time zone. A `CRON_TZ=` or `TZ=` prefix in the expression SHALL set the time zone when no location option is given. A prefix combined with a location option SHALL be rejected with an error.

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
