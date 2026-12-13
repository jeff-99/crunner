# task-execution Specification

## Purpose

Defines how a scheduled task is executed: trigger windows and metadata, backfill, the maximum-drift rule, callbacks and run statistics.

## Requirements

### Requirement: Trigger metadata
Each task invocation SHALL receive a context and a snapshot of its trigger metadata: expected and actual trigger time, trigger window start and end, last run, last successful and last errored run times, run counts and the last error.

#### Scenario: Task receives its window
- **WHEN** a task is invoked
- **THEN** the metadata contains the window start and end that this run covers

### Requirement: Trigger windows
The windows of a task SHALL be contiguous and non-overlapping: each window SHALL start exactly at the end of the task's previous successful window, and its end SHALL be a point of the schedule's sequence computed from the previous window's end, independent of when runs actually started or finished. The first window SHALL start at the task's restored covered-until point when the state store holds state for it; otherwise when the task is first scheduled — at registration on a running scheduler, at Start for a task registered while the scheduler was idle — or at NotBefore when backfilling. A window normally spans one step of the schedule; after a run is skipped for drift or a caught-up task's run fails, the next window spans several steps (see Drift skipping and Failed runs leave their window open). Window starts and ends SHALL always be points of the schedule's sequence, except a restored covered-until point, which is whatever the previous run saved.

#### Scenario: First window
- **WHEN** a task without backfill is registered on a running scheduler and runs for the first time
- **THEN** its window starts at the registration time and ends at the schedule's next run time

#### Scenario: First window of a task registered before Start
- **WHEN** an interval task of 10 seconds is registered on an idle scheduler and the scheduler is started 1 minute later
- **THEN** its first window starts at the Start time and ends 10 seconds later, and the run is not skipped

#### Scenario: Late start does not shift windows
- **WHEN** an interval task of 10 seconds with window [T, T+10s) starts its run 2 seconds late
- **THEN** its next window is [T+10s, T+20s), not [T+10s, T+22s)

#### Scenario: Windows stay on the grid over time
- **WHEN** an interval task of 10 seconds runs 100 times, each run starting with a small delay
- **THEN** the 100th window ends exactly 1000 seconds after the first window's start

### Requirement: Backfill
When backfill is enabled and NotBefore is set, the scheduler SHALL run the task immediately and repeatedly for each window from NotBefore until a window ends in the future, after which the task runs on its normal schedule.

#### Scenario: Catch up past windows
- **WHEN** an interval task of 10 seconds is registered with backfill and NotBefore 100 seconds in the past
- **THEN** it runs back-to-back for each past window and then continues on schedule

### Requirement: Drift skipping
The expected trigger time of a run SHALL be the end of its trigger window. When a task that is not backfilling would start more than its maximum drift (default 30 seconds) after its expected trigger time, for whatever reason including the time taken by its own previous run or time spent waiting in the ready queue for a free slot, the run SHALL be skipped: it SHALL NOT be executed and the task's skip callback SHALL be invoked once. The next run's window SHALL start at the skipped window's start and end at the first point of the schedule's sequence after the current time, and that run SHALL be triggered at that end as normal. No part of the timeline SHALL be left uncovered. A run that would start late by at most the maximum drift SHALL start immediately. The skip callback SHALL be invoked asynchronously so that it never blocks scheduling, and any number of simultaneous skips SHALL NOT stall the scheduler. The removed callback SHALL NOT be invoked for a skipped run.

#### Scenario: Excessive drift
- **WHEN** an interval task of 10 seconds with MaxDrift 5 seconds has window [10s, 20s) and its timer fires at 27s
- **THEN** the run is not executed, the skip callback is called once, and the next run has window [10s, 30s) and is triggered at 30s

#### Scenario: Long pause
- **WHEN** the same task's timer for window [10s, 20s) fires at 83s because the process was paused
- **THEN** the skip callback is called once, no run is executed at 83s, and the next run has window [10s, 90s) and is triggered at 90s

#### Scenario: Restart after a long stop
- **WHEN** the scheduler is stopped at 15s while the same task's window [10s, 20s) is pending and started again at 83s
- **THEN** the skip callback is called once, and the next run has window [10s, 90s) and is triggered at 90s

#### Scenario: Long-running task is not skipped
- **WHEN** an interval task of 10 seconds with MaxDrift 5 seconds has window [10s, 20s), its run starts at 20s and takes 12.5 seconds, and the next window is [20s, 30s)
- **THEN** the next run starts immediately at 32.5s with window [20s, 30s), because it is late by 2.5 seconds, which is within MaxDrift, and the skip callback is not called

#### Scenario: Overrun beyond MaxDrift
- **WHEN** the same task has window [40s, 50s) and the previous run, started at 40s, takes 19 seconds
- **THEN** at 59s the run for window [40s, 50s) is skipped because it would be 9 seconds late, the skip callback is called once, and the next run has window [40s, 60s) and is triggered at 60s

#### Scenario: Blocking skip callback
- **WHEN** a run is skipped for drift and its skip callback blocks indefinitely
- **THEN** other tasks keep running on their schedules and the skipped task's next run is still scheduled

#### Scenario: Mass skip
- **WHEN** more runs are skipped for drift at the same moment than the scheduler's internal queue capacity (more than 100 tasks)
- **THEN** every skipped task is rescheduled and the scheduler continues to run tasks

#### Scenario: Stop waits for skip callbacks
- **WHEN** Stop is called while a skip callback is running
- **THEN** Stop returns only after that callback has returned

#### Scenario: Skip does not call the removed callback
- **WHEN** a run is skipped for drift on a task that has both a skip callback and a removed callback
- **THEN** only the skip callback is called

#### Scenario: Skip metadata
- **WHEN** a run with window [10s, 20s) is skipped for drift at 27s
- **THEN** the skip callback receives trigger metadata with window start 10s, window end 20s, the run's expected trigger time, and 27s as actual trigger time

#### Scenario: Skipped after waiting for a slot
- **GIVEN** a scheduler with a maximum of 1 concurrent run, whose slot is taken by a run that returns at 28s, and an interval task of 10 seconds with MaxDrift 5 seconds whose run for window [10s, 20s) is queued at 20s
- **WHEN** the slot becomes free at 28s
- **THEN** the queued run is not executed, the skip callback is called once with 28s as actual trigger time, and the next run has window [10s, 30s) and is triggered at 30s

#### Scenario: Queued run within drift
- **GIVEN** the same setup, but the slot becomes free at 23s
- **WHEN** the queued run is started
- **THEN** it executes with window [10s, 20s) and 23s as actual trigger time, and the skip callback is not called

### Requirement: Non-overlapping runs
A task SHALL NOT run concurrently with itself; the next run is scheduled only after the current run returns.

#### Scenario: Long-running task
- **WHEN** a task runs longer than its interval
- **THEN** no second instance of that task is started while it runs

### Requirement: Callbacks
The scheduler SHALL call the task's success callback after a run that returns nil, and its error callback with the error after a run that returns an error or panics. A panicking run SHALL be treated as an errored run whose error is a panic error carrying the panic value and stack trace. It SHALL call the task's skip callback when a run is skipped for drift (see Drift skipping), and the task's removed callback only when the task is removed or replaced.

#### Scenario: Error callback
- **WHEN** a task returns an error
- **THEN** the error callback is called with that error and the error count is incremented

#### Scenario: Success callback
- **WHEN** a task returns nil
- **THEN** the success callback is called and the success count is incremented

#### Scenario: Panic reported as error
- **WHEN** a task panics with value `"boom"`
- **THEN** the error callback is called with a panic error whose value is `"boom"` and which includes a stack trace, the error count is incremented, and the success callback is not called

### Requirement: Task timeout
Each run SHALL receive a context that is cancelled when the scheduler stops or when the task timeout elapses. The task timeout SHALL be the task's own timeout option if set, otherwise the scheduler-wide task timeout, which defaults to 30 days. A timeout of zero or less SHALL mean the run is only cancelled when the scheduler stops.

#### Scenario: Scheduler stop cancels the run
- **WHEN** the scheduler is stopped during a run
- **THEN** the run's context is cancelled

#### Scenario: Default timeout
- **WHEN** a task runs on a scheduler created without a task timeout option
- **THEN** the run's context has a deadline 30 days after the run starts

#### Scenario: Scheduler-wide timeout
- **WHEN** the scheduler is created with a task timeout of 5 seconds and a task runs for longer
- **THEN** the run's context is cancelled 5 seconds after the run starts

#### Scenario: Per-task override
- **WHEN** the scheduler task timeout is 5 seconds and a task is registered with its own timeout of 1 second
- **THEN** that task's run context is cancelled 1 second after the run starts

#### Scenario: Timeout disabled
- **WHEN** the effective task timeout is zero
- **THEN** the run's context has no deadline

### Requirement: Panic containment
A panic raised by a task function SHALL NOT terminate the process or the scheduler. After a panicking run the task SHALL be rescheduled as after any errored run, and other tasks SHALL keep running.

#### Scenario: Scheduler survives a panicking task
- **WHEN** a task panics on every run
- **THEN** the process keeps running, the task is run again on its next scheduled window, and other registered tasks keep running on their schedules

#### Scenario: Panic with an error value
- **WHEN** a task panics with an `error` value
- **THEN** the panic error passed to the error callback unwraps to that original error

### Requirement: Failed runs leave their window open
A run that returns an error, panics or is cancelled SHALL NOT mark its window as covered. For a task that is not backfilling, the next window SHALL start at the failed window's start and end at the first point of the schedule's sequence after the time the failure was handled, so the failed span is merged into the next run as for a drift skip, but without invoking the skip callback. Run counts, the last error and the callbacks SHALL be updated as for any errored run.

#### Scenario: Failed window merged into the next
- **WHEN** an interval task of 10 seconds fails its run for window [10s, 20s) at 20s
- **THEN** its next run has window [10s, 30s) and is triggered at 30s

#### Scenario: Window grows while runs keep failing
- **WHEN** the same task also fails its runs for windows [10s, 30s) and [10s, 40s), each at the end of its window
- **THEN** its next run has window [10s, 50s)

#### Scenario: Success closes the window
- **WHEN** the run for window [10s, 50s) succeeds
- **THEN** the next run has window [50s, 60s)

#### Scenario: Long failing run
- **WHEN** the run for window [10s, 20s) starts at 20s and fails at 45s
- **THEN** its next run has window [10s, 50s) and is triggered at 50s, on time

#### Scenario: Panicking run
- **WHEN** an interval task of 10 seconds panics in its run for window [10s, 20s) at 20s
- **THEN** its next run has window [10s, 30s)

#### Scenario: First run fails
- **WHEN** an interval task of 10 seconds is registered at 0s on a running scheduler and its first run, for window [0s, 10s), fails at 10s
- **THEN** its next run has window [0s, 20s)

#### Scenario: Failure does not call the skip callback
- **WHEN** a task with a skip callback fails a run
- **THEN** the skip callback is not called and the task's queue priority boost is unchanged

#### Scenario: Failure followed by drift
- **WHEN** an interval task of 10 seconds with MaxDrift 5 seconds fails its run for window [10s, 20s) at 20s and its next run, for window [10s, 30s), is skipped for drift at 37s
- **THEN** the next run has window [10s, 40s)

#### Scenario: Run cut off by Stop is covered again after Start
- **WHEN** a run for window [10s, 20s) with MaxDrift 30 seconds is still executing when Stop is called, returns the context error, and the scheduler is started again at 25s
- **THEN** the task's next window is [10s, 20s) and, being 5 seconds late within MaxDrift, it runs immediately

### Requirement: Failed backfill windows are retried
When a run of a backfilling task fails, the task SHALL run the same window again, with the same start and end. The retry SHALL become due 500 milliseconds after the failed run returned and SHALL start as soon as the scheduler can run it. Retries SHALL continue until the window succeeds, after which backfilling continues with the next window. The retry delay is fixed and not configurable.

#### Scenario: Backfill run fails
- **WHEN** a backfilling interval task of 10 seconds with NotBefore 100 seconds in the past fails its run for window [-80s, -70s)
- **THEN** 500 milliseconds later it runs window [-80s, -70s) again

#### Scenario: Backfill continues after a successful retry
- **WHEN** the retried run for window [-80s, -70s) succeeds
- **THEN** the task immediately runs window [-70s, -60s) and keeps backfilling

#### Scenario: Retries are not skipped for drift
- **WHEN** a backfilling task with MaxDrift 1 second fails the same window five times
- **THEN** each retry runs, about 500 milliseconds apart, and the skip callback is not called
