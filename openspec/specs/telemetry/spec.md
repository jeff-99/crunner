# telemetry Specification

## Purpose
Lets applications that embed crunner observe it through OpenTelemetry traces, metrics and logs by handing it their existing providers, without crunner owning any OpenTelemetry SDK setup.

## Requirements

### Requirement: Providers are supplied by the host
The scheduler SHALL accept a tracer provider, a meter provider and a logger provider as scheduler options. For each signal without an explicit option, it SHALL use the corresponding OpenTelemetry global provider.

#### Scenario: Explicit providers are used
- **WHEN** a scheduler is created with a tracer, meter and logger provider and a task runs
- **THEN** the span, metrics and log records for that run are delivered to those providers and not to the global ones

#### Scenario: Global providers are the default
- **WHEN** a scheduler is created without provider options and the application has installed global providers
- **THEN** crunner's telemetry is delivered to the global providers

#### Scenario: Global provider installed after creation
- **WHEN** a scheduler is created before the application installs its global tracer provider, and a task runs afterwards
- **THEN** the run's span is delivered to the newly installed provider

#### Scenario: Nothing configured
- **WHEN** no provider option is given and no global provider is installed
- **THEN** the scheduler behaves exactly as without telemetry and no error is returned

#### Scenario: Signals are independent
- **WHEN** only a meter provider is given
- **THEN** metrics go to it, and traces and logs use the global providers

### Requirement: crunner does not own the OpenTelemetry pipeline
The scheduler SHALL NOT set global providers, propagators or resources, SHALL NOT create exporters, and SHALL NOT shut down or flush a provider, including on Stop.

#### Scenario: Stop leaves providers usable
- **WHEN** the scheduler is stopped
- **THEN** the supplied providers are neither shut down nor flushed, and no global provider has been changed by crunner

### Requirement: Instrumentation identity
All spans, metrics and log records SHALL be produced under one instrumentation scope named after the crunner module, and every attribute and metric name SHALL start with `crunner.`.

#### Scenario: Scope name
- **WHEN** telemetry is collected from a run
- **THEN** its instrumentation scope name is `github.com/jeff-99/crunner`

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

### Requirement: Tags and annotations on spans
A run's span SHALL carry each of the task's tags as an attribute named `crunner.tag.<key>`, and each annotation the invocation made, including when it failed or panicked, as an attribute named `crunner.annotation.<key>`. Tags and annotations SHALL NOT be added to metrics.

#### Scenario: Tags on the span
- **WHEN** a task registered with tag `tenant_id=t1` runs
- **THEN** its span has attribute `crunner.tag.tenant_id` with value `t1`

#### Scenario: Annotations on the span
- **WHEN** a task annotates its invocation with `export_id=x-123` and then fails
- **THEN** its span has attribute `crunner.annotation.export_id` with value `x-123`

#### Scenario: No tags on metrics
- **WHEN** a task registered with tag `tenant_id=t1` runs
- **THEN** none of crunner's metric data points has a `tenant_id` attribute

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

### Requirement: Scheduler state gauges
The scheduler SHALL expose observable gauges for the number of registered tasks, the number of runs executing and the number of runs waiting for a free slot, read at collection time.

#### Scenario: Gauges reflect current state
- **WHEN** two tasks are registered, one run is executing and one is queued, and metrics are collected
- **THEN** the gauges report 2 registered tasks, 1 running run and 1 queued run

### Requirement: Telemetry does not affect scheduling
Telemetry SHALL NOT change when runs start, their windows, drift decisions, callbacks or lifecycle behaviour, and a failing or slow provider SHALL NOT make a run fail.

#### Scenario: Identical behaviour
- **WHEN** the same schedule is run with and without providers configured
- **THEN** the sequence of runs, windows and skips is identical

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

### Requirement: State store failures are counted
The scheduler SHALL record a counter of failed state store calls, with an operation attribute of `load`, `record` or `delete`, incremented once for each call that returns an error.

#### Scenario: Failed record counted
- **WHEN** the store returns an error from a Record call
- **THEN** the store error counter increases by 1 with operation `record`

#### Scenario: Failed load counted
- **WHEN** the store returns an error from a Load call
- **THEN** the store error counter increases by 1 with operation `load`

#### Scenario: Successful calls not counted
- **WHEN** store calls succeed
- **THEN** the store error counter does not change
