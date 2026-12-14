# Spec Delta

## MODIFIED Requirements

### Requirement: Scheduler construction
The library SHALL provide a constructor that returns an idle scheduler, configurable through functional options for the logger, the task summary interval, the task timeout, the schedule timeout, the internal queue size and the maximum number of concurrent runs.

#### Scenario: Default construction
- **WHEN** a scheduler is created without options
- **THEN** it is idle, logs nothing, and uses a task summary interval of 30 seconds, a task timeout of 30 days, a schedule timeout of 1 minute, a queue size of 100 and no limit on concurrent runs

#### Scenario: Queue size clamped
- **WHEN** a scheduler is created with a queue size below 1
- **THEN** the scheduler uses a queue size of 1

#### Scenario: Negative concurrent-run limit
- **WHEN** a scheduler is created with a maximum number of concurrent runs below 0
- **THEN** the scheduler uses no limit on concurrent runs

### Requirement: Stopping the scheduler
Stopping a running scheduler SHALL cancel the scheduler context, stop all pending timers, drop every run waiting in the ready queue, and wait for running tasks to return until the caller-supplied context is done. Dropped runs SHALL NOT be executed and SHALL NOT invoke any callback, and their windows SHALL remain uncovered. When all tasks have returned, the scheduler SHALL be idle. If the caller's context ends first, Stop SHALL return an error wrapping the context's error and the scheduler SHALL become idle only after the remaining tasks return.

#### Scenario: Stop waits for running tasks
- **WHEN** Stop is called while a task is executing
- **THEN** the task's context is cancelled and Stop returns only after the task has returned

#### Scenario: Stop when not running
- **WHEN** Stop is called on an idle scheduler
- **THEN** Stop returns no error

#### Scenario: Restart after stop
- **WHEN** a stopped scheduler is started again
- **THEN** its registered tasks are scheduled again

#### Scenario: Stop bounded by context
- **GIVEN** a running task that ignores context cancellation
- **WHEN** Stop is called with a context that times out after 1 second
- **THEN** Stop returns after about 1 second with an error that matches `context.DeadlineExceeded`

#### Scenario: Start while still draining
- **GIVEN** Stop has returned a timeout error and a task is still running
- **WHEN** Start is called
- **THEN** Start returns an error and no tasks are scheduled

#### Scenario: Idle after draining
- **GIVEN** Stop has returned a timeout error
- **WHEN** the remaining task finally returns
- **THEN** the scheduler becomes idle and can be started again

#### Scenario: Stop drops queued runs
- **GIVEN** a scheduler with a maximum of 1 concurrent run, a running task and a task with a run waiting in the ready queue that has a skip callback
- **WHEN** Stop is called
- **THEN** the queued run is not executed, none of its callbacks is called, and after the next Start its window is covered by a later run according to the drift rules
