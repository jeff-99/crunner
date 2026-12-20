# task-inspection Specification

## Purpose

Lets callers inspect registered tasks — identity, next run, current trigger window and run statistics — through read-only snapshots.

## Requirements

### Requirement: Inspect a single task
The scheduler SHALL return a snapshot of a registered task by ID, and report when no task with that ID is registered.

#### Scenario: Known task
- **WHEN** `Task(id)` is called for a registered task
- **THEN** a snapshot with that ID is returned and the found flag is true

#### Scenario: Unknown task
- **WHEN** `Task(id)` is called with an ID that is not registered
- **THEN** a zero snapshot is returned and the found flag is false

### Requirement: Task snapshot contents
A task snapshot SHALL contain the task ID, the next scheduled run time, the trigger window start and end, the last run, last successful run and last errored run times, the run, success and error counts, the last error, the task's priority, and its status. The window SHALL be the window of the upcoming run while the task is waiting or queued, and the window of the executing run while a run is in progress. While a run is queued, the next run time SHALL be its expected trigger time. Times that do not apply SHALL be zero.

#### Scenario: After a successful run
- **WHEN** a task has run once successfully and is scheduled again
- **THEN** its snapshot reports count 1, success count 1, error count 0, its last run time, the status waiting, and the next run time and window of the upcoming run

#### Scenario: Run in progress
- **WHEN** a task is inspected while its run is executing
- **THEN** its snapshot reports the status running

#### Scenario: Errored run
- **WHEN** a task has returned an error once
- **THEN** its snapshot reports error count 1, the error, and the time of that run as last errored run time

#### Scenario: Not yet scheduled
- **WHEN** a task is registered on an idle scheduler and inspected
- **THEN** its snapshot reports zero counts, no next run time and the status idle

#### Scenario: After Stop
- **WHEN** a scheduler with a waiting task is stopped and the task is inspected
- **THEN** its snapshot reports no next run time and the status idle, and keeps its counts

#### Scenario: Schedule error
- **WHEN** a task's schedule returns an error and the task is inspected
- **THEN** its snapshot reports no next run time and the status stalled

#### Scenario: Queued run
- **WHEN** a task with priority 4 is inspected while its run for window [10s, 20s) waits in the ready queue
- **THEN** its snapshot reports priority 4, the status queued, window [10s, 20s) and 20s as next run time

#### Scenario: After Stop with a queued run
- **WHEN** a scheduler is stopped while a task's run is queued and the task is inspected
- **THEN** its snapshot reports the status idle and no next run time

### Requirement: Listing in a stable order
The scheduler SHALL return the snapshots of all registered tasks ordered by task ID, including tasks whose IDs were generated at registration.

#### Scenario: Generated IDs are discoverable
- **WHEN** a task is registered without an ID and the registered tasks are listed
- **THEN** the listing contains a snapshot whose ID is the generated ID, and that ID can be used with the single-task lookup and with removal

### Requirement: Snapshot isolation
Snapshots SHALL be independent copies: mutating a snapshot does not affect the scheduler, later scheduler activity does not change an already returned snapshot, and inspection is safe to call at any time, including concurrently with running tasks, Start and Stop.

#### Scenario: Snapshot does not change
- **WHEN** a snapshot is taken and the task runs again afterwards
- **THEN** the earlier snapshot still reports the previous counts

#### Scenario: Concurrent inspection
- **WHEN** inspection is called repeatedly from another goroutine while tasks run
- **THEN** the race detector reports no data race

### Requirement: Task status
A task snapshot SHALL report exactly one status: idle when the task is registered but not being scheduled because the scheduler is not running or the task has not been scheduled yet, waiting when its next run is scheduled, queued when a due run waits for a free slot, running when a run is executing, suspended when the task was suspended after too many failures, and stalled when the task is registered but not scheduled because computing its next run or loading its saved state failed. When more than one could apply, the first of running, queued, suspended, stalled, waiting and idle SHALL be reported.

#### Scenario: Waiting
- **WHEN** a task on a running scheduler is waiting for its next run
- **THEN** its snapshot reports the status waiting

#### Scenario: Idle before start
- **WHEN** a task is registered on a scheduler that has not been started
- **THEN** its snapshot reports the status idle

#### Scenario: Running and queued
- **WHEN** a task's run is executing, and when a task's run waits for a free slot
- **THEN** the snapshots report the statuses running and queued respectively

#### Scenario: Retry pending
- **WHEN** a task's attempt failed and its retry is waiting for its delay
- **THEN** its snapshot reports the status waiting and the retry's due time as next run time

#### Scenario: Statuses have names
- **WHEN** a status is converted to a string
- **THEN** it reads idle, waiting, queued, running, suspended or stalled

### Requirement: Task problems in snapshots
A task snapshot SHALL report a problem when the task is stalled. The problem SHALL be the underlying error, SHALL be nil for every other status, and SHALL be cleared when the problem is resolved.

#### Scenario: Schedule error reported
- **WHEN** a task's schedule returns an error and the task is inspected
- **THEN** its snapshot reports the status stalled, no next run time and a problem matching that error

#### Scenario: State load error reported
- **WHEN** loading a task's saved state fails and the task is inspected
- **THEN** its snapshot reports the status stalled, no next run time and a problem matching the store's error

#### Scenario: Problem cleared
- **GIVEN** a task whose state failed to load
- **WHEN** a later load succeeds and the task is scheduled
- **THEN** its snapshot reports the status waiting and no problem

#### Scenario: Healthy task
- **WHEN** a task that is waiting for its next run is inspected
- **THEN** its snapshot reports no problem

### Requirement: Scheduler health
The scheduler SHALL provide a health snapshot with whether it is running, the number of registered tasks, the number of tasks in each status, the total number of failed state store calls, and the last state store error with the time it occurred. The snapshot SHALL report the scheduler as ready when it is running and no task is stalled. Reading it SHALL be safe from any goroutine and SHALL NOT block scheduling.

#### Scenario: Idle scheduler
- **WHEN** the health of a scheduler that has not been started is read
- **THEN** it reports not running, not ready, and the number of registered tasks, all idle

#### Scenario: Ready scheduler
- **WHEN** the health of a running scheduler whose tasks are all healthy is read
- **THEN** it reports running and ready with no stalled task

#### Scenario: Stalled task
- **WHEN** the health of a running scheduler with one task whose schedule fails is read
- **THEN** it reports one stalled task and is not ready

#### Scenario: Store failures counted
- **WHEN** a state store fails two Record calls and one Delete call
- **THEN** the health reports three store errors and the last error and its time

#### Scenario: Suspended tasks do not make it unready
- **WHEN** a task has been suspended after too many failures
- **THEN** the health counts one suspended task and the scheduler is still ready
