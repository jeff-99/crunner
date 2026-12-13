# Design

## Context

See proposal.md for motivation. crunner is embedded in host applications, so the host owns the OpenTelemetry SDK. Instrumentation points already exist in `scheduler.go`: `startRun` (run goroutine, task call, success/error callbacks), `skipRun`, the schedule-failure branch of `scheduleWindow`, `handleRunResult` and `emitTaskSummaries`. Run counts and queue state are owned by the main loop and published to inspectors through `TaskInfo` snapshots (`ScheduledTasks`), which are safe to read from any goroutine. Logging is zerolog with about 40 call sites, mostly trace/debug.

## Goals / Non-Goals

**Goals:**
- Attach to providers the host already has, using only the OpenTelemetry API.
- Make a run observable as a span whose context flows into the task.
- Keep the zero-configuration path free of behaviour change and cheap.

**Non-Goals:**
- Providing any SDK setup helper, exporter or `Shutdown` wiring.
- Mirroring every zerolog line as an OTel log record.
- Per-task telemetry opt-out or custom attributes (can be added later).

## Decisions

**Providers as scheduler options, global as default.** `WithTracerProvider(trace.TracerProvider)`, `WithMeterProvider(metric.MeterProvider)`, `WithLoggerProvider(log.LoggerProvider)`. `New` resolves each one (`otel.GetTracerProvider()`, `otel.GetMeterProvider()`, `otel.GetLoggerProvider()`) once and obtains the tracer, meter and logger from it. The global API returns delegating providers, so an SDK installed after `New` is picked up without re-resolving. Alternative: a single `WithTelemetry(Config)` struct. Rejected: three independent options match the existing option style, and let a host override one signal only.

**API-only dependency.** crunner imports `go.opentelemetry.io/otel`, `/trace`, `/metric` and `/log` (the log API is a separate module, stable from v1.48; the deprecated `log/global` package is not used because `otel.GetLoggerProvider` exists). The SDK modules are imported only from tests, using synchronous in-memory recorders that start no goroutines (`sdk/trace/tracetest.SpanRecorder`, `sdk/metric.ManualReader`, and `log/logtest.Recorder`), which keeps them usable inside `testing/synctest`. Alternative: a bundled `crunnerotel` setup package. Rejected: it would own what the host must own.

**Internal `telemetry` struct.** A private type in `telemetry.go` holds the tracer, logger and instruments, built in `New`. Hook methods (`startRun`, `endRun`, `recordSkip`, `logEvent`) are called from `scheduler.go`. With no-op providers every call is cheap and no `if enabled` branches are needed in the scheduler code. Alternative: an interface with a nil implementation. Unnecessary given the API's own no-ops.

**Span per executed run, ended when the task returns.** `startRun` starts a span named `crunner.run` (kind internal; the task ID is an attribute, keeping the name low-cardinality) from the run's context `ctx` (derived from the scheduler context, so a span in the context given to Start becomes the parent). The task context `taskCtx` is derived from that span context, so task code and its callbacks see it. Attributes: `crunner.task.id`, `crunner.run.window_start`, `crunner.run.window_end`, `crunner.run.expected_trigger_time` (RFC 3339 strings), `crunner.run.drift` (seconds, float), `crunner.run.count` (runs completed before this one), plus `crunner.tag.<key>` for each tag, set at start, and `crunner.annotation.<key>` for each annotation, added just before the span ends from the annotations the sealed invocation hands over. Tags are not put on metrics: unbounded tag values would blow up metric cardinality. The span is ended and its error recorded right after the task returns and before the callbacks run, so callback time is not part of task duration; the callbacks still receive the context carrying the (ended) span so that logs they emit correlate. A recovered panic is recorded via `RecordError` on the `*PanicError`. Alternatives: a span for the whole schedule window (rejected, too long-lived and uneven), spans for skips (rejected: no work happens; a counter and a log record suffice), span links to the previous run (deferred).

**Metrics.** Instruments, all in the module scope:

| Name | Kind | Unit | Attributes |
|---|---|---|---|
| `crunner.task.runs` | Int64Counter | `{run}` | `crunner.task.id`, `crunner.run.outcome` (`success`/`error`) |
| `crunner.task.skips` | Int64Counter | `{run}` | `crunner.task.id` |
| `crunner.task.run.duration` | Float64Histogram | `s` | `crunner.task.id`, `crunner.run.outcome` |
| `crunner.task.run.drift` | Float64Histogram | `s` | `crunner.task.id` |
| `crunner.tasks.registered` | Int64ObservableGauge | `{task}` | none |
| `crunner.runs.active` | Int64ObservableGauge | `{run}` | none |
| `crunner.runs.queued` | Int64ObservableGauge | `{run}` | none |

Counters and histograms are recorded from the run goroutine (finished runs) and `skipRun` (skips); the OTel instruments are goroutine-safe. The gauges use one registered callback that calls `ScheduledTasks()` and counts `Running` and `Queued`, so no new shared counters are added and the main loop's ownership rules hold. The callback is unregistered when the scheduler is stopped and re-registered on Start, so a stopped scheduler is not kept alive by a long-lived meter provider. Alternative: UpDownCounters updated in the main loop. Rejected: drift between the counter and the real state across Stop (dropped queued runs) is easy to get wrong.

**Logs only for significant events, in addition to zerolog.** A `logEvent(ctx, severity, body, attrs...)` helper emits OTel records at the five places in the spec (failed run, skip, suspension, schedule failure, summary), alongside the existing zerolog lines. Run events use the run's context so the record carries trace ID and span ID; the panic stack is added as `exception.stacktrace`, and the error as `exception.message`/`exception.type`. Alternatives: a zerolog hook or writer that forwards everything (rejected: zerolog hooks cannot read the event's fields and a writer would have to re-parse JSON; also floods the host's log pipeline with trace-level noise), replacing zerolog with `log/slog` plus an OTel slog bridge (rejected: breaking change to `WithLogger`, out of scope).

**Cardinality is the host's responsibility.** The task ID is a metric attribute because per-task data is the main use. IDs are chosen by the host (or generated as `task-<random>` when empty, which is unbounded if tasks are registered and replaced continuously). This is documented, and hosts that need it can use metric views to drop the attribute. Not solved in this change.

**No effect on behaviour.** Provider calls never return errors to scheduling code, and no telemetry call is made while holding anything the main loop waits on. The main loop gets no new blocking calls; span and metric work for a run happens in the run goroutine, and skip metrics/logs are recorded in `skipRun`, which already runs on the main loop and only does non-blocking API calls.

## Risks / Trade-offs

- [The OTel log API is still beta and may change] → Pin the version, isolate all use behind `telemetry.go`, so a change touches one file.
- [New third-party dependencies in a library that avoids them] → API modules only, they are tiny and carry no transitive SDK; recorded as a deliberate exception in the proposal.
- [Task ID cardinality on metrics] → Documented; hosts can drop the attribute with views.
- [Slow custom provider on the main loop via `skipRun`] → Only non-blocking API calls are made; the SDK's processors are asynchronous or batch. Documented that providers must not block.
- [Global providers can only be delegated once per process, so tests that install globals interfere with each other] → Only one test installs global providers; every other test passes its own providers.
