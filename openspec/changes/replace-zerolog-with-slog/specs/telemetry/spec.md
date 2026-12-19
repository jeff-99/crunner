## REMOVED Requirements

### Requirement: Significant events are emitted as log records
**Reason**: Replaced by "Significant events are emitted as OpenTelemetry log records", which refers to the slog logger; scenarios cannot be dropped or renamed through a MODIFIED block.
**Migration**: None; the emitted records are unchanged.

## ADDED Requirements

### Requirement: Significant events are emitted as OpenTelemetry log records
The scheduler SHALL emit an OpenTelemetry log record, in addition to its output on the `*slog.Logger` set with `WithLogger`, for a failed or panicked run (severity error), a run skipped for drift (warn), a task suspended after too many failures (error), a schedule that failed to compute its next run (error) and each periodic task summary (info). Records SHALL carry the task ID and, for run events, the run's trace context.

#### Scenario: Failed run log
- **WHEN** a task run returns an error
- **THEN** an error-severity record is emitted with the task ID and the error message, correlated with the run's span

#### Scenario: Skip log
- **WHEN** a run is skipped for drift
- **THEN** a warn-severity record is emitted with the task ID, the window and the drift

#### Scenario: Suspension log
- **WHEN** a task is suspended after too many consecutive failures
- **THEN** an error-severity record is emitted with the task ID, the consecutive failure count and the last error

#### Scenario: Application logger unchanged
- **WHEN** a logger provider is supplied
- **THEN** the `*slog.Logger` set with `WithLogger` still receives the same records (level, message and attributes) as without it
