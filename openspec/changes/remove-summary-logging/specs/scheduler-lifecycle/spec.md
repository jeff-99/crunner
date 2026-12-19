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
- **WHEN** a scheduler with a handler at info level runs a task every 250 ms successfully for one minute
- **THEN** the handler receives no records at info level or above

## REMOVED Requirements

### Requirement: Periodic task summaries
**Reason**: The OpenTelemetry run, skip and retry metrics report the same counts already aggregated, and how often and in what format to report activity is the host's decision.
**Migration**: Remove `WithSummaryInterval`. Use the `crunner.task.runs` counter (by `crunner.run.outcome`), `crunner.task.skips` and `crunner.task.retries` through `WithMeterProvider`, or count runs in `WithSuccessCallback` and `WithErrorCallback`.
