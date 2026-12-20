## ADDED Requirements

### Requirement: Task problems in snapshots
A task snapshot SHALL report a problem when the task is registered but is not being scheduled because computing its next run failed or loading its saved state failed. The problem SHALL be the underlying error, SHALL be nil while the task is healthy, and SHALL be cleared when the problem is resolved. A task that is only waiting, running, queued, suspended or completed SHALL NOT report a problem.

#### Scenario: Schedule error reported
- **WHEN** a task's schedule returns an error and the task is inspected
- **THEN** its snapshot reports no next run time and a problem matching that error

#### Scenario: State load error reported
- **WHEN** loading a task's saved state fails and the task is inspected
- **THEN** its snapshot reports no next run time and a problem matching the store's error

#### Scenario: Problem cleared
- **GIVEN** a task whose state failed to load
- **WHEN** a later load succeeds and the task is scheduled
- **THEN** its snapshot reports no problem

#### Scenario: Healthy task
- **WHEN** a task that is waiting for its next run is inspected
- **THEN** its snapshot reports no problem

### Requirement: Scheduler health
The scheduler SHALL provide a health snapshot with whether it is running, the number of registered tasks, the number of tasks with a problem, suspended tasks and paused tasks, the total number of failed state store calls, and the last state store error with the time it occurred. The snapshot SHALL report the scheduler as ready when it is running and no task has a problem. Reading it SHALL be safe from any goroutine and SHALL NOT block scheduling.

#### Scenario: Idle scheduler
- **WHEN** the health of a scheduler that has not been started is read
- **THEN** it reports not running, not ready, and the number of registered tasks

#### Scenario: Ready scheduler
- **WHEN** the health of a running scheduler whose tasks are all healthy is read
- **THEN** it reports running and ready with no parked tasks

#### Scenario: Parked task
- **WHEN** the health of a running scheduler with one task whose schedule fails is read
- **THEN** it reports one parked task and is not ready

#### Scenario: Store failures counted
- **WHEN** a state store fails two Record calls and one Delete call
- **THEN** the health reports three store errors and the last error and its time

#### Scenario: Suspended tasks counted
- **WHEN** a task has been suspended after too many failures
- **THEN** the health counts one suspended task and the scheduler is still ready
