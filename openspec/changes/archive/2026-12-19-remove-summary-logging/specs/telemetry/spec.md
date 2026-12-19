## MODIFIED Requirements

### Requirement: Significant events are emitted as OpenTelemetry log records
The scheduler SHALL emit an OpenTelemetry log record, in addition to its output on the `*slog.Logger` set with `WithLogger`, for a failed or panicked run (severity error), a run skipped for drift (warn), a task suspended after too many failures (error) and a schedule that failed to compute its next run (error). It SHALL NOT emit periodic summary records. Records SHALL carry the task ID and, for run events, the run's trace context.

#### Scenario: Failed run log
- **WHEN** a task run returns an error
- **THEN** an error-severity record is emitted with the task ID and the error message, correlated with the run's span

#### Scenario: Skip log
- **WHEN** a run is skipped for drift
- **THEN** a warn-severity record is emitted with the task ID, the window and the drift

#### Scenario: Suspension log
- **WHEN** a task is suspended after too many consecutive failures
- **THEN** an error-severity record is emitted with the task ID, the consecutive failure count and the last error

#### Scenario: No summary records
- **WHEN** a task runs successfully several times over more than a minute
- **THEN** no info-severity log record is emitted for it

#### Scenario: Application logger unchanged
- **WHEN** a logger provider is supplied
- **THEN** the `*slog.Logger` set with `WithLogger` still receives the same records (level, message and attributes) as without it
