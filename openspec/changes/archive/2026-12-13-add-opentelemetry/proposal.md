# Proposal

## Why

crunner is a library that runs inside other applications, and those applications already run an OpenTelemetry pipeline. Today a host can only see crunner through zerolog lines and the callbacks it registers per task. It cannot see runs as traces, track run counts, duration or drift as metrics, or correlate crunner's log events with its own telemetry. The host should get all three signals by pointing crunner at the providers it already has, with no extra setup code.

## What Changes

- Add scheduler options `WithTracerProvider`, `WithMeterProvider` and `WithLoggerProvider` that take the OpenTelemetry API provider interfaces. When an option is not given, crunner uses the matching OpenTelemetry global provider, so an application that has installed global providers gets telemetry without further configuration, and one that has not gets no-op behaviour.
- crunner only depends on the OpenTelemetry API packages. It never creates or configures an SDK, exporter, resource or sampler, never sets a global provider, and never shuts down or flushes a provider. The host owns all of that.
- **Traces**: every executed run is wrapped in a span. The task function receives a context carrying that span, so spans the task creates nest under it and the host's own instrumentation (HTTP clients, database drivers) is correlated with the run. Failed and panicked runs record the error and set the span status to error. The task's tags and the annotations the invocation made are attached to the span as attributes.
- **Metrics**: counters for runs (by outcome) and drift skips, histograms for run duration and drift, and observable gauges for registered tasks, running runs and queued runs.
- **Logs**: significant scheduler events (failed or panicked run, skipped run, task suspension, schedule failure, periodic task summary) are also emitted as OpenTelemetry log records carrying the trace context of the run they belong to. The zerolog logger and `WithLogger` are unchanged and keep receiving everything they receive today.
- All instrumentation uses one instrumentation scope named after the module, and attribute names are in a `crunner.` namespace.
- No behaviour of scheduling, windows, drift, callbacks or lifecycle changes. Without any OpenTelemetry setup, the added cost is the no-op provider calls.

## Capabilities

### New Capabilities
- `telemetry`: how crunner is attached to the host's OpenTelemetry providers, and the spans, metrics and log records it emits for runs, skips and scheduler events.

### Modified Capabilities

None. Existing capabilities keep their requirements; telemetry is purely additive and observational.

## Impact

- Code: `scheduler.go` (new scheduler options, instrumentation hooks in `startRun`, `skipRun`, `scheduleWindow` failure handling and `emitTaskSummaries`), a new internal telemetry file, and new tests.
- API: additive only. New `WithTracerProvider`, `WithMeterProvider`, `WithLoggerProvider`. No breaking API or behaviour changes.
- Dependencies: adds the OpenTelemetry API modules `go.opentelemetry.io/otel`, `.../otel/trace`, `.../otel/metric` and `.../otel/log`. This is a deliberate exception to the "avoid new third-party dependencies" guideline, because no standard-library alternative exists. The OpenTelemetry SDK is a test-only dependency, never a dependency of importing applications' build beyond what they already have.
- Depends on: `add-concurrency-limit` (its queue state feeds the queued-runs gauge), `add-task-metadata` (tags and annotations on spans, and the `Invocation` the instrumentation reads) and `add-failure-suspension` (the suspension log record). All of them are implemented and archived.
- Out of scope: tags as metric attributes (cardinality), bridging every zerolog line to OpenTelemetry, a zerolog-to-OTel bridge, creating or exporting via an SDK, per-task opt-out of telemetry, spans for skipped runs, and telemetry for the `add-cron-daemon` process.
