## MODIFIED Requirements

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
