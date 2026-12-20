# Observability

crunner reports through three channels: a `*slog.Logger`, OpenTelemetry (traces, metrics and log records), and
snapshots you can read in code. Nothing is emitted unless you configure it: the logger discards output by
default, and OpenTelemetry uses the global providers, which do nothing until your application installs some.

## Logs

```go
logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
scheduler := crunner.New(crunner.WithLogger(logger))
```

The rule: **info and above report changes of state, never individual runs**, so their volume does not depend on
how often a task runs. A task that runs every 250 ms and keeps failing logs one warning when it starts failing,
not four lines a second.

| Level | Messages |
|---|---|
| Error | "Failed to get next run time from schedule"; "Failed to load task state; the task is not scheduled and the load is retried" (first failure of a series); "Failed to save task state"; "Failed to delete task state"; "Task suspended after too many consecutive failures; register it again to resume"; "Task panicked" (every panic, with its stack) |
| Warn | "Task started failing"; "Task run skipped due to excessive drift; ..." (first skip of a series); "Retry dropped: it could not start within MaxDrift"; "Stop gave up waiting for running tasks" |
| Info | "Scheduler started" (with the number of tasks) and "Scheduler stopped"; "Task registered", "Task replaced", "Task removed"; "Task backfilling" and "Task caught up"; "Task recovered" (after failures) and "Task runs again after skips"; "Task state loaded after failed attempts"; "Task completed; its saved state is kept" |
| Debug | "Task finished successfully"; "Task failed" (later failures of a series); "Task attempt failed; retrying"; "Scheduling task timer"; repeated skips and load failures; wrong-state `Start` and `Stop` calls |
| Trace | The scheduler's internals. Set the handler's minimum level to `crunner.LevelTrace` to see them. |

Every record has a `task` attribute. Per-run errors still reach the error callback, the metrics, the spans and the
debug log.

## OpenTelemetry

Pass your providers, or install them globally:

```go
crunner.New(
	crunner.WithTracerProvider(tp),
	crunner.WithMeterProvider(mp),
	crunner.WithLoggerProvider(lp),
)
```

crunner only uses the OpenTelemetry API; it never creates, configures or shuts down a provider. The
instrumentation scope is `github.com/jeff-99/crunner`.

| Signal | Name | Meaning |
|---|---|---|
| Span | `crunner.run` | One per executed attempt, with the task ID, invocation ID, attempt, window, expected time and drift. Task code that starts its own span from `ctx` becomes a child. |
| Counter | `crunner.task.runs` | Finished invocations, once at their final outcome, by `crunner.run.outcome` (`success` or `error`) |
| Counter | `crunner.task.retries` | Retries scheduled after a failed attempt |
| Counter | `crunner.task.skips` | Runs skipped for drift |
| Counter | `crunner.store.errors` | Failed state store calls, by `operation` (`load`, `record`, `delete`) |
| Histogram | `crunner.task.run.duration` | Attempt duration, seconds |
| Histogram | `crunner.task.run.drift` | How late each invocation started, seconds, at its first attempt. Backfill lag does not show here. |
| Gauges | `crunner.tasks.registered`, `crunner.runs.active`, `crunner.runs.queued` | Registered tasks, executing runs, runs waiting for a slot |
| Log records | failed runs, retries, skips, suspensions, schedule failures | The same events as the logs above, with the run's trace context |

### Cardinality

The task ID is a metric attribute (`crunner.task.id`). A host that registers an unbounded number of tasks
should drop it with a metric view, as below. Tags and annotations go on spans only, never on metrics.

### Prometheus

With OpenTelemetry's Prometheus exporter, the metrics above are served on `/metrics`:

```go
exporter, err := otelprom.New() // go.opentelemetry.io/otel/exporters/prometheus
if err != nil {
	log.Fatal(err)
}
// Drop the task ID from crunner's metrics when you register many tasks.
dropTaskID := sdkmetric.NewView(
	sdkmetric.Instrument{Scope: instrumentation.Scope{Name: "github.com/jeff-99/crunner"}},
	sdkmetric.Stream{AttributeFilter: attribute.NewDenyKeysFilter("crunner.task.id")},
)
provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(exporter), sdkmetric.WithView(dropTaskID))

scheduler := crunner.New(crunner.WithMeterProvider(provider))
http.Handle("/metrics", promhttp.Handler())
```

Alerts worth having: `crunner.store.errors` increasing, `crunner.task.runs{crunner.run.outcome="error"}`
rising for a task, `crunner.task.skips` rising (the scheduler cannot keep up, or MaxDrift is too small), and
`crunner.runs.queued` staying above zero (the concurrency limit is too low).

## In code

- `scheduler.Task(id)` and `scheduler.ScheduledTasks()` return snapshots with `Status`, `Problem`, the next run
  time, the window, the counts and the last error.
- `scheduler.Health()` returns whether the scheduler is running, the number of tasks per status, and the
  failed state store calls. A readiness probe:

```go
http.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
	if !scheduler.Health().Ready() { // running, and no task is stalled
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
})
```

- Callbacks: `WithSuccessCallback`, `WithErrorCallback`, `WithSkipCallback`, `WithRemovedCallback`,
  `WithCompletedCallback` and the scheduler-wide `WithSuspendCallback` receive the invocation and let you count
  or alert on exactly what you care about.
- The state store's invocation log (`outcome`, `error`, `annotations`, `manual`) is the durable history.
