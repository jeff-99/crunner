# task-execution Specification

## Purpose

Defines how a scheduled task is executed: trigger windows and metadata, backfill, the maximum-drift rule, callbacks and run statistics.

## Requirements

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
The scheduler SHALL call the task's success callback after an invocation whose final attempt returns nil, and its error callback with the error after an invocation whose final attempt returns an error or panics. Callbacks SHALL be invoked once per invocation, at its final outcome, and SHALL NOT be invoked for attempts that are retried (see task-retries). A panicking run SHALL be treated as an errored run whose error is a panic error carrying the panic value and stack trace. It SHALL call the task's skip callback when a run is skipped for drift (see Drift skipping), and the task's removed callback only when the task is removed or replaced.

#### Scenario: Error callback
- **WHEN** a task returns an error
- **THEN** the error callback is called with that error and the error count is incremented

#### Scenario: Success callback
- **WHEN** a task returns nil
- **THEN** the success callback is called and the success count is incremented

#### Scenario: Panic reported as error
- **WHEN** a task panics with value `"boom"`
- **THEN** the error callback is called with a panic error whose value is `"boom"` and which includes a stack trace, the error count is incremented, and the success callback is not called

#### Scenario: Retried attempts do not call back
- **WHEN** a task with a retry policy fails its first two attempts for a window and succeeds on the third
- **THEN** the error callback is not called, the success callback is called once, the success count is incremented by 1 and the error count is unchanged

#### Scenario: Error callback after the last attempt
- **WHEN** a task with a policy of 2 retries fails all three attempts for a window
- **THEN** the error callback is called once, with the error of the third attempt, and the error count is incremented by 1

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
An invocation whose final attempt returns an error, panics or is cancelled SHALL NOT mark its window as covered. For a task that is not backfilling, the next window SHALL start at the failed window's start and end at the first point of the schedule's sequence after the time the final failure was handled, so the failed span is merged into the next run as for a drift skip, but without invoking the skip callback. An attempt that is retried SHALL NOT merge its window; its retry runs the same window. Run counts, the last error and the callbacks SHALL be updated as for any errored run.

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

#### Scenario: Merge after the last retry
- **WHEN** an interval task of 10 seconds with MaxDrift 30 seconds and a policy of 1 retry with initial delay 3 seconds fails its attempts for window [10s, 20s) at 20s and at 23s
- **THEN** its next invocation has window [10s, 30s) and is triggered at 30s

### Requirement: Failed backfill windows are retried
When an invocation of a backfilling task finally fails, the task SHALL run the same window again, with the same start and end, as a new invocation. The new invocation SHALL become due 500 milliseconds after the final attempt returned and SHALL start as soon as the scheduler can run it. This SHALL continue until the window succeeds, after which backfilling continues with the next window. This delay is fixed and not configurable; a task's retry policy applies within each invocation (see task-retries).

#### Scenario: Backfill run fails
- **WHEN** a backfilling interval task of 10 seconds with NotBefore 100 seconds in the past and no retry policy fails its run for window [-80s, -70s)
- **THEN** 500 milliseconds later it runs window [-80s, -70s) again as a new invocation

#### Scenario: Backfill continues after a successful retry
- **WHEN** the re-run for window [-80s, -70s) succeeds
- **THEN** the task immediately runs window [-70s, -60s) and keeps backfilling

#### Scenario: Retries are not skipped for drift
- **WHEN** a backfilling task with MaxDrift 1 second and no retry policy fails the same window five times
- **THEN** each re-run runs, about 500 milliseconds apart, and the skip callback is not called

### Requirement: NotAfter limit
The scheduler SHALL NOT execute a run whose trigger window ends after the task's NotAfter time. When the next window would end after NotAfter, the task SHALL complete. A window is a single window or a merged one (after a drift skip, a failed run or a long outage); a merged window that ends after NotAfter SHALL NOT be executed, and the part of it before NotAfter SHALL NOT be run separately.

#### Scenario: Interval task stops at NotAfter
- **WHEN** a 10-second interval task is registered with NotAfter 35 seconds after registration
- **THEN** it runs for the windows ending at 10, 20 and 30 seconds and then completes

#### Scenario: Window ending exactly at NotAfter
- **WHEN** a task's next window ends exactly at NotAfter
- **THEN** that run is executed

#### Scenario: Backfill bounded by NotAfter
- **WHEN** a task with backfill has NotBefore and NotAfter both in the past
- **THEN** it backfills only the windows ending at or before NotAfter and then completes

#### Scenario: Merged window straddling NotAfter
- **WHEN** a 10-second interval task with NotAfter at 50 seconds is skipped for drift on window [30s, 40s) and its next window would be [30s, 70s)
- **THEN** that window is not executed and the task completes

### Requirement: Maximum number of runs
The scheduler SHALL complete a task when its run count reaches the configured maximum number of runs. The run count SHALL be the task's persisted count, so the limit holds across restarts and re-registrations. Successful and failed runs SHALL count; runs skipped for excessive drift SHALL NOT count.

#### Scenario: Limited runs
- **WHEN** an interval task is registered with a maximum of 3 runs
- **THEN** it runs exactly 3 times and then completes

#### Scenario: Skipped runs not counted
- **WHEN** a task with a maximum of 2 runs has one run skipped for drift
- **THEN** it still executes 2 runs before completing

#### Scenario: Failed runs counted
- **WHEN** a task with a maximum of 2 runs has its first run fail
- **THEN** it executes one more run and then completes

#### Scenario: Limit holds across a restart
- **GIVEN** a task with a maximum of 3 runs whose saved state has a count of 2
- **WHEN** a new scheduler with that store registers it and starts
- **THEN** it executes exactly 1 more run and then completes

### Requirement: Completion of limited tasks
When a task completes because of NotAfter or its maximum number of runs, the scheduler SHALL stop scheduling it and drop it from its registered tasks and its memory. Completion SHALL NOT delete the task's saved state or its run log, and SHALL NOT call the removed callback; only RemoveTask deletes saved state. A task registered under the ID of a task that has completed SHALL complete again, without executing a run, for as long as its saved state and options still reach a limit. Raising the limit on re-registration SHALL let the task continue from its saved state.

#### Scenario: Completed task unregistered
- **WHEN** a task reaches its maximum number of runs
- **THEN** it is no longer listed by ScheduledTasks and its removed callback was not called

#### Scenario: History is kept
- **WHEN** a task completes because of its limit
- **THEN** the state store receives no Delete call for it, and its saved state still holds the final count and covered-until point

#### Scenario: RemoveTask still deletes
- **WHEN** RemoveTask is called for a registered task that has not completed
- **THEN** its saved state is deleted as before

#### Scenario: Completed task is not run again after a restart
- **GIVEN** a task with a maximum of 3 runs whose saved state has a count of 3
- **WHEN** a new scheduler with that store registers it and starts
- **THEN** no run is executed and the task completes

#### Scenario: Raising the limit continues the task
- **GIVEN** the same saved state
- **WHEN** the task is registered with a maximum of 5 runs
- **THEN** it executes 2 more runs from its saved covered-until point and then completes

#### Scenario: Replacement while completing
- **WHEN** a task completes at the same moment a task with the same ID is registered
- **THEN** the replacement stays registered

### Requirement: Completed callback
A task MAY have a completed callback. The scheduler SHALL call it once each time it completes the task, with a snapshot of the task and the reason, the maximum number of runs or NotAfter. The callback SHALL be invoked asynchronously so that it never blocks scheduling, and Stop SHALL wait for it. It SHALL NOT be called for a task that is removed or replaced, and the removed callback SHALL NOT be called for a completed task.

#### Scenario: Completed callback after the last run
- **WHEN** a task with a maximum of 3 runs and a completed callback finishes its third run
- **THEN** the callback is called once with reason maximum number of runs and a snapshot with count 3

#### Scenario: Completed callback at NotAfter
- **WHEN** a task with NotAfter completes because its next window would end after NotAfter
- **THEN** the callback is called once with reason NotAfter

#### Scenario: Completed callback again after a restart
- **WHEN** a completed task is registered again on a new scheduler with the same store
- **THEN** the callback is called again when the task completes from its saved state

#### Scenario: Blocking completed callback
- **WHEN** a completed callback blocks indefinitely
- **THEN** other tasks keep running on their schedules

#### Scenario: Stop waits for the completed callback
- **WHEN** Stop is called while a completed callback is running
- **THEN** Stop returns only after that callback has returned

### Requirement: Completion when the schedule is exhausted
When a task's schedule reports that it has no further runs, the scheduler SHALL complete the task as defined by `add-run-limits`: stop scheduling it, drop it from its registered tasks, keep its saved state and run log, not call its removed callback, and call its completed callback once with the reason schedule exhausted. The task SHALL complete only after its last run has finished or been skipped.

#### Scenario: One-time task completes after its run
- **WHEN** a one-time task has run and has a completed callback
- **THEN** it is no longer listed by ScheduledTasks, its removed callback was not called, the completed callback was called once with reason schedule exhausted, and no Delete call reached the state store

#### Scenario: Skipped one-time task completes
- **WHEN** the run of a one-time task is skipped for drift
- **THEN** the skip callback is called once, the skip is recorded without moving the covered-until point, and the task then completes

#### Scenario: Failed one-time task completes
- **WHEN** the run of a one-time task fails
- **THEN** the error is recorded and the task completes without a second run in the process, and its covered-until point has not moved

#### Scenario: Uncovered window runs again after a restart
- **GIVEN** a one-time task whose run failed and whose covered-until point is before its time
- **WHEN** a new scheduler with that store registers it again
- **THEN** it runs again

#### Scenario: Covered one-time task is not run again
- **GIVEN** a one-time task that ran successfully, so its covered-until point is its time
- **WHEN** a new scheduler with that store registers it again
- **THEN** no run is executed and the task completes

#### Scenario: Same ID with a later time continues
- **GIVEN** the same saved state
- **WHEN** a one-time task with a later time is registered under the same ID
- **THEN** it runs once with a window from the earlier time to the later time

#### Scenario: Task ID reusable after completion
- **WHEN** a one-time task has completed and a new task is registered under the same ID
- **THEN** the new task is scheduled from the saved state, and no removed callback is called for the completed task

#### Scenario: Window never starts after it ends
- **WHEN** a task's first window would start after its end because its schedule returned a time before the registration time
- **THEN** the window starts at its end

### Requirement: Catching up ends when the scheduler stops
When the scheduler computes a task's next window by stepping through points of its schedule that are already in the past, as after a skip for drift, a failed window or a restart after downtime, it SHALL stop doing so as soon as the scheduler is stopped. A computation that ends for that reason SHALL NOT be reported as a schedule failure, and the task SHALL be scheduled again by the next start.

#### Scenario: Stop during catch-up
- **GIVEN** a custom schedule that advances one second per call and a task whose catch-up needs millions of calls
- **WHEN** the scheduler is stopped while the catch-up is running
- **THEN** the catch-up ends promptly and Stop returns

#### Scenario: Stop during catch-up is not a failure
- **WHEN** a catch-up is ended by a stop
- **THEN** no error is logged for the task, no schedule failure is recorded in telemetry, and the next start schedules the task

#### Scenario: Catch-up without a stop is unchanged
- **WHEN** a task whose saved state is one hour old on an interval of one second is started
- **THEN** its next window is computed as before and the task runs on its schedule
