## ADDED Requirements

### Requirement: Draining the scheduler
The scheduler SHALL provide a way to drain a running scheduler: it SHALL stop all pending timers, drop every run waiting in the ready queue and every retry that has not started, and wait, until the caller-supplied context is done, for running tasks to return without cancelling their contexts. Each run that returns SHALL be recorded in the state store and its callbacks SHALL be called as usual, and its task SHALL NOT be scheduled again. When all running tasks have returned, the scheduler SHALL be idle and the call SHALL return no error. If the caller's context ends first, the scheduler SHALL cancel the remaining tasks as a stop does and the call SHALL return an error wrapping the context's error. Draining an idle scheduler SHALL return no error. A stop during a drain SHALL cancel the running tasks at once. While a drain is in progress, starting the scheduler SHALL return an error.

#### Scenario: Running task finishes and is recorded
- **GIVEN** a task whose run for window [0s, 10s) takes 5 seconds
- **WHEN** the scheduler is drained 2 seconds into the run
- **THEN** the task's context is not cancelled, the run finishes, its state with covered-until 10s and its record reach the store, its success callback is called, and the drain returns no error

#### Scenario: Nothing new starts
- **WHEN** the scheduler is drained while one task is running and another is due in 1 second
- **THEN** the other task does not start and no task is scheduled again after its run

#### Scenario: Queued runs are dropped
- **GIVEN** a scheduler with a maximum of 1 concurrent run, a running task and a task with a run waiting in the ready queue
- **WHEN** the scheduler is drained
- **THEN** the queued run is not executed and none of its callbacks is called

#### Scenario: Drain bounded by context
- **GIVEN** a running task that takes 10 minutes
- **WHEN** the scheduler is drained with a context that times out after 1 second
- **THEN** the task's context is cancelled after 1 second and the drain returns an error that matches `context.DeadlineExceeded`

#### Scenario: Stop escalates a drain
- **GIVEN** a drain that is waiting for a running task
- **WHEN** Stop is called
- **THEN** the running task's context is cancelled at once

#### Scenario: Pending retry finalised
- **GIVEN** a task whose first attempt failed and whose retry is waiting for its delay
- **WHEN** the scheduler is drained
- **THEN** the retry is not started and the invocation's final outcome, the failure of its first attempt, is saved

#### Scenario: Restart after a drain
- **WHEN** a drained scheduler is started again
- **THEN** its registered tasks are scheduled from the covered-until points that the drain saved
