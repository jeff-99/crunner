# task-control Specification

## Purpose
Defines how a host controls a registered task while the scheduler runs: starting an invocation of it on demand, and pausing and resuming it without losing its saved progress.

## Requirements

### Requirement: Running a task now
The scheduler SHALL provide a way to start an invocation of a registered task immediately, outside its schedule. The invocation SHALL go through the ready queue, the concurrency limit and the task's priority like a due run, SHALL use the task's retry policy, callbacks, telemetry and state store, and SHALL count in the task's statistics, run limit and suspension. The call SHALL return once the invocation has been queued or started, not when it finishes.

#### Scenario: Run now
- **WHEN** a task that is waiting for its next run is run now
- **THEN** an invocation of the task starts at once, flagged as manual, and the task keeps its schedule afterwards

#### Scenario: Goes through the concurrency limit
- **GIVEN** a scheduler with a maximum of 1 concurrent run and a running task
- **WHEN** another task is run now
- **THEN** its invocation waits in the ready queue until the slot is free

#### Scenario: Counts like any run
- **WHEN** a task with a maximum of 3 runs is run now once and then runs twice on its schedule
- **THEN** it completes after the third run

### Requirement: Window of a manual run
A manual invocation SHALL have the window from the task's covered-until point to the time of the call, an expected trigger time equal to the time of the call, and no drift. When the task has no covered-until point yet, the window SHALL be empty, starting and ending at the time of the call. When the invocation succeeds, the task's covered-until point SHALL move to the end of that window and the next scheduled window SHALL start there. When it fails, the window SHALL stay open and be merged into the next one as for any failed run.

#### Scenario: Window up to now
- **GIVEN** an interval task of 10 seconds whose last successful window ended at 20s
- **WHEN** it is run now at 27s and succeeds
- **THEN** the invocation's window is [20s, 27s) and the next scheduled window starts at 27s

#### Scenario: Cron stays on its grid
- **GIVEN** a cron task for every hour that last covered until 09:00
- **WHEN** it is run now at 09:20 and succeeds
- **THEN** the invocation's window is [09:00, 09:20) and the next scheduled run is at 10:00 with the window [09:20, 10:00)

#### Scenario: Failed manual run
- **WHEN** a manual run for window [20s, 27s) fails on a task with an interval of 10 seconds
- **THEN** covered-until stays at 20s, and the next window starts at 20s and ends at 37s

#### Scenario: Never run before
- **WHEN** a task that has not been scheduled yet is run now
- **THEN** the invocation's window is empty and starts and ends at the time of the call

### Requirement: Manual runs can be rejected
Running a task now SHALL return an error for an unknown task ID, matching the task-not-found error, and for a scheduler that is not running. It SHALL return an error matching the run-rejected error, and start nothing, when the task already has a run executing or queued, when the task is suspended, or when the time of the call is after the task's NotAfter.

#### Scenario: Unknown task
- **WHEN** a task that is not registered is run now
- **THEN** an error matching the task-not-found error is returned

#### Scenario: Scheduler not running
- **WHEN** a task is run now while the scheduler is idle
- **THEN** an error matching the not-running error is returned

#### Scenario: Run in progress
- **WHEN** a task is run now while one of its runs is executing
- **THEN** an error matching the run-rejected error is returned and no second invocation starts

#### Scenario: Suspended task
- **WHEN** a suspended task is run now
- **THEN** an error matching the run-rejected error is returned

### Requirement: Pausing a task
The scheduler SHALL provide a way to pause a registered task on a running scheduler. A paused task SHALL start no runs, SHALL have no pending timer, SHALL have a run waiting in the ready queue dropped without executing it or calling any callback, and SHALL leave its windows uncovered. A run that is executing SHALL finish and be recorded, and the task SHALL NOT be scheduled afterwards. Pausing SHALL NOT delete saved state, count as a failure or a skip, or call any callback. Pausing a paused task SHALL succeed. A task that is not registered SHALL return the task-not-found error and an idle scheduler the not-running error.

#### Scenario: Paused task does not run
- **WHEN** an interval task of 10 seconds is paused and 35 seconds pass
- **THEN** the task does not run and its snapshot reports it as paused with no next run time

#### Scenario: Pause during a run
- **WHEN** a task is paused while its run executes
- **THEN** the run finishes, its result is recorded and the task is not scheduled again

#### Scenario: Pause drops a queued run
- **GIVEN** a scheduler with a maximum of 1 concurrent run and a task with a run waiting in the ready queue
- **WHEN** the task is paused
- **THEN** the queued run is not executed and none of its callbacks is called

#### Scenario: Pause keeps saved state
- **WHEN** a task with saved state is paused
- **THEN** its saved state is unchanged in the store

### Requirement: Resuming a task
Resuming a paused task SHALL schedule it from its covered-until point as after downtime: the windows that passed while it was paused SHALL be merged into one, and the usual drift rules SHALL decide whether that run starts or is skipped and merged into the next. Resuming a task that is not paused SHALL succeed and change nothing. A paused task SHALL be unpaused by a stop and start of the scheduler and by a replacement, and a pause SHALL NOT be saved in the state store.

#### Scenario: Resume within drift
- **GIVEN** an interval task of 10 seconds with MaxDrift 30 seconds that was paused at 12s
- **WHEN** it is resumed at 25s
- **THEN** it runs at once with window [10s, 20s)

#### Scenario: Resume after a long pause
- **GIVEN** an interval task of 10 seconds with MaxDrift 5 seconds that was paused at 12s
- **WHEN** it is resumed at 95s
- **THEN** the late run is skipped once with the skip callback and the next run covers [10s, 100s)

#### Scenario: Pause does not survive a restart
- **WHEN** a paused task's scheduler is stopped and started again
- **THEN** the task is scheduled again

#### Scenario: Paused snapshot
- **WHEN** a paused task is inspected
- **THEN** its snapshot reports the status paused and no next run time

### Requirement: Paused status
A paused task SHALL report the status paused in its snapshot. The status SHALL rank after running and queued and before suspended, so that a task paused while its run executes reports running until the run ends and then reports paused. The scheduler's health SHALL count paused tasks.

#### Scenario: Paused during a run
- **WHEN** a task is paused while its run executes, and inspected before and after the run ends
- **THEN** its snapshot reports the status running and then the status paused

#### Scenario: Paused counted in health
- **WHEN** one task is paused and the scheduler's health is read
- **THEN** it counts one paused task and the scheduler is still ready
