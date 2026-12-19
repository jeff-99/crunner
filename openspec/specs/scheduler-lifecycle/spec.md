# scheduler-lifecycle Specification

## Purpose

Defines how a scheduler instance is created, started and stopped, and how scheduler-wide options apply.

## Requirements

### Requirement: Scheduler construction
The library SHALL provide a constructor that returns an idle scheduler, configurable through functional options for the logger, the task timeout, the schedule timeout, the internal queue size and the maximum number of concurrent runs. The logger option SHALL accept a standard-library structured logger (`*slog.Logger`); when no logger or a nil logger is given, the scheduler SHALL discard all log output.

#### Scenario: Default construction
- **WHEN** a scheduler is created without options
- **THEN** it is idle, logs nothing, and uses a task timeout of 30 days, a schedule timeout of 1 minute, a queue size of 100 and no limit on concurrent runs

#### Scenario: Queue size clamped
- **WHEN** a scheduler is created with a queue size below 1
- **THEN** the scheduler uses a queue size of 1

#### Scenario: Negative concurrent-run limit
- **WHEN** a scheduler is created with a maximum number of concurrent runs below 0
- **THEN** the scheduler uses no limit on concurrent runs

#### Scenario: Custom structured logger
- **WHEN** a scheduler is created with a `*slog.Logger` whose handler records entries and a task runs
- **THEN** the handler receives structured records carrying the task ID as an attribute

#### Scenario: Nil logger
- **WHEN** a scheduler is created with a nil `*slog.Logger`
- **THEN** it behaves as if no logger was given and logs nothing

#### Scenario: No periodic output
- **WHEN** a scheduler with a handler at info level is started, a task is registered that runs every 250 ms successfully for one minute, and the scheduler is stopped
- **THEN** the handler receives exactly three records at info level or above: the scheduler start, the task registration and the scheduler stop

#### Scenario: A failing task logs its state changes, not every run
- **WHEN** a scheduler with a handler at info level runs a task every 250 ms whose first 5 runs fail and whose later runs succeed
- **THEN** the handler receives one warn record when the task starts failing and one info record when it recovers, and no record for each failed run

### Requirement: Starting the scheduler
Starting an idle scheduler SHALL derive a scheduler context from the given context and schedule every task registered so far.

#### Scenario: Start with pre-registered tasks
- **WHEN** tasks are registered and the scheduler is then started
- **THEN** each registered task is scheduled for its first run

#### Scenario: Start twice
- **WHEN** Start is called on a scheduler that is already running
- **THEN** Start returns an error and the running scheduler is unaffected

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

### Requirement: Concurrency safety
All exported scheduler methods SHALL be safe to call concurrently with each other and with running tasks, including Start and Stop themselves, and the scheduler SHALL NOT perform unsynchronised concurrent access to per-task state such as timers and trigger metadata, or to its own lifecycle state such as the scheduler context.

#### Scenario: Concurrent register, remove and stop under the race detector
- **WHEN** tasks are registered, replaced and removed from several goroutines while the scheduler is running and tasks are executing, and then Stop is called, with the race detector enabled
- **THEN** no data race is reported and Stop returns after all running tasks have returned

#### Scenario: Metadata updated while summaries are emitted
- **WHEN** tasks complete runs while the periodic summary is being produced, with the race detector enabled
- **THEN** no data race is reported and run counts reflect every completed run

#### Scenario: Replaced task's pending timer does not run it
- **WHEN** a task with a pending timer is replaced or removed and its old timer fires afterwards
- **THEN** the old task is not executed

#### Scenario: Concurrent Start, Stop, registration and removal
- **WHEN** Start and Stop are called repeatedly from several goroutines while other goroutines register and remove tasks, with the race detector enabled
- **THEN** no data race is reported, calls that do not apply to the current state return their usual error or no-op, and a final Stop leaves the scheduler idle

### Requirement: Trace log level
The library SHALL export a `LevelTrace` log level equal to `slog.Level(-8)` and SHALL log its most verbose internal scheduling messages at that level, below debug.

#### Scenario: Trace messages hidden at debug level
- **WHEN** the configured handler's minimum level is debug and a task is scheduled and run
- **THEN** no records at `LevelTrace` are emitted

#### Scenario: Trace messages visible at trace level
- **WHEN** the configured handler's minimum level is `LevelTrace` and a task is scheduled and run
- **THEN** records at `LevelTrace` describing scheduling steps are emitted
