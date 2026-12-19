## MODIFIED Requirements

### Requirement: Each executed run has a span
The scheduler SHALL start one internal span for every attempt it executes and end it when the task function returns. The span SHALL carry the task ID, the invocation ID, the attempt number, the trigger window start and end, the expected trigger time, the drift, and the number of invocations the task completed before this one. The context passed to the task function and to its success and error callbacks SHALL carry the span of the attempt concerned.

#### Scenario: Successful run
- **WHEN** a task run completes without error
- **THEN** one span has been ended for it, with status unset, the task ID, invocation ID, attempt 1, window start, window end, expected trigger time and drift as attributes

#### Scenario: Span per attempt
- **WHEN** a task fails its first attempt and succeeds on its retry
- **THEN** two spans have been ended with the same invocation ID, attempts 1 and 2, the first with status error and the second with status unset

#### Scenario: Task spans nest under the run span
- **WHEN** a task starts its own span from the context it received
- **THEN** that span's parent is the run's span

#### Scenario: Parent context
- **WHEN** a run starts
- **THEN** its span is a new root span, unless the context given to Start already carries a span, in which case it is a child of that span

#### Scenario: Failed run
- **WHEN** a task returns an error
- **THEN** the run's span records that error and has status error

#### Scenario: Panicked run
- **WHEN** a task panics
- **THEN** the run's span records the panic as an error and has status error, and the run is reported as a failure as before

#### Scenario: Skipped and queued runs
- **WHEN** a run is skipped for drift
- **THEN** no span is created for it

### Requirement: Run and skip metrics
The scheduler SHALL record a counter of finished invocations with the task ID and an outcome of `success` or `error`, incremented once per invocation at its final outcome; a counter of retries with the task ID, incremented each time a retry is scheduled; a counter of invocations skipped for drift with the task ID; a histogram of attempt duration in seconds, recorded for every executed attempt; and a histogram of drift in seconds, recorded at the start of each invocation's first attempt only.

#### Scenario: Run counters
- **WHEN** one run succeeds and one run fails for the same task
- **THEN** the run counter has a value of 1 for outcome `success` and 1 for outcome `error`, both with that task ID

#### Scenario: Skip counter
- **WHEN** a run is skipped for drift
- **THEN** the skip counter for that task increases by 1 and the run counter does not change

#### Scenario: Duration and drift
- **WHEN** a run starts 2s after its expected trigger time and the task takes 5s
- **THEN** the drift histogram records 2 and the duration histogram records 5

#### Scenario: Retries counted separately
- **WHEN** a task fails two attempts of one invocation and succeeds on the third
- **THEN** the retry counter for that task increases by 2, the run counter increases by 1 for outcome `success` only, the duration histogram records three values and the drift histogram records one

### Requirement: Significant events are emitted as OpenTelemetry log records
The scheduler SHALL emit an OpenTelemetry log record, in addition to its output on the `*slog.Logger` set with `WithLogger`, for an invocation that finally failed or panicked (severity error), a failed attempt that is retried (warn), a run skipped for drift (warn), a task suspended after too many failures (error) and a schedule that failed to compute its next run (error). It SHALL NOT emit periodic summary records. Records SHALL carry the task ID and, for run events, the invocation ID, the attempt number and the attempt's trace context.

#### Scenario: Failed run log
- **WHEN** a task run returns an error and is not retried
- **THEN** an error-severity record is emitted with the task ID, invocation ID, attempt number and the error message, correlated with the run's span

#### Scenario: Retry log
- **WHEN** a task's first attempt returns an error and a retry is scheduled
- **THEN** a warn-severity record is emitted with the task ID, invocation ID, attempt 1, the error message and the retry's due time, and no error-severity record is emitted for that attempt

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
