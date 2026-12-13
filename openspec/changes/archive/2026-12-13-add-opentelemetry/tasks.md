# Tasks

## 1. Dependencies and wiring

- [x] 1.1 Add the OpenTelemetry API modules (`otel`, `otel/trace`, `otel/metric`, `otel/log`) to `go.mod` and the SDK modules needed by tests; verify `go build ./...` succeeds and the non-test import graph contains no `go.opentelemetry.io/otel/sdk`
- [x] 1.2 Add `WithTracerProvider`, `WithMeterProvider` and `WithLoggerProvider` scheduler options and a private `telemetry` struct built in `New` (global providers as default, instrumentation scope `github.com/jeff-99/crunner`); verify with unit tests that explicit providers are used, globals are the default, a global installed after `New` is picked up, and nothing configured is a no-op without error
- [x] 1.3 Add a test helper that records spans, reads metrics through a manual reader and records log records, for use by the following groups

## 2. Traces

- [x] 2.1 Start the run span in `startRun`, derive the task context and callback context from it, and end it right after the task returns; verify tests for attributes, nesting of a task-created span, parent from the Start context, and no span for skipped runs
- [x] 2.2 Record errors and panics on the span and set error status; verify tests for a returned error and a panic (using `testing/synctest` for timing-dependent assertions)
- [x] 2.3 Attach tags and annotations to the span as attributes; verify tests for "Tags on the span", "Annotations on the span" and "No tags on metrics"

## 3. Metrics

- [x] 3.1 Add the run and skip counters and the duration and drift histograms and record them from the run goroutine and `skipRun`; verify tests for success and error outcomes, skip counting, and a 2s drift with a 5s run using `testing/synctest`
- [x] 3.2 Add the registered, active and queued observable gauges with one callback over `ScheduledTasks()`, registered on Start and unregistered on Stop; verify a test with `WithMaxConcurrentRuns(1)` that reports 2 registered, 1 active and 1 queued, and that Stop unregisters the callback

## 4. Logs

- [x] 4.1 Add the `logEvent` helper and emit records for failed/panicked runs, skipped runs, task suspensions, schedule failures and periodic summaries, with trace context for run events; verify tests for each event's severity, attributes and trace/span IDs, and that the zerolog output is unchanged

## 5. Behaviour and docs

- [x] 5.1 Verify with a test that running the same schedule with and without providers yields identical runs, windows and skips, and that Stop neither shuts down nor flushes the providers and crunner changes no globals
- [x] 5.2 Document the options, signals, attribute names and the task ID cardinality note in the package docs, and add a runnable example showing how a host passes its providers; verify `go vet ./...` and `go test ./...` pass, with the example compiled
