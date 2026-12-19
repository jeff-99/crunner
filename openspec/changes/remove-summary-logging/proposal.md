# Proposal

## Why

While it runs, the scheduler logs a per-task summary every 30 seconds at info level, configured with `WithSummaryInterval`. The same summary is also emitted as an OpenTelemetry log record. The summary was added so that high-frequency tasks (for example every 250 ms) would show up at info level without a log line per run.

Since then, crunner has gained OpenTelemetry metrics: `crunner.task.runs` by outcome, `crunner.task.skips`, `crunner.task.retries`, and the duration and drift histograms. They report the same counts already aggregated, at whatever cadence and in whatever format the host chooses. The summary is now a second, fixed-format way to report run counts, with its own ticker, its own bookkeeping (`lastReported*` fields), its own option and its own OpenTelemetry log record. How and when to report activity is the host's decision, not the library's.

## What Changes

- **BREAKING**: remove `WithSummaryInterval`.
- **BREAKING** (behaviour): the scheduler no longer logs "Task summary" lines on the logger set with `WithLogger`, and no longer emits "Task summary" OpenTelemetry log records. Healthy tasks produce no info-level output. Per-run logging is unchanged: a successful run logs at debug, and a failed run logs at error.
- Remove the summary ticker from the main loop, `emitTaskSummaries`, the `summaryInterval` and `lastReported*` fields, and the telemetry `recordSummary`.
- No other behaviour changes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `scheduler-lifecycle`: construction no longer has a summary interval, and the "Periodic task summaries" requirement is removed.
- `telemetry`: the list of significant events that are emitted as log records no longer includes task summaries.

## Impact

- Code: `scheduler.go` (`WithSummaryInterval`, the `summaryInterval` field and default, `emitTaskSummaries`, the `lastReported*` fields, the ticker case in `mainLoop`), `telemetry.go` (`recordSummary` and the doc comment that lists log records), `scheduler_test.go` and `telemetry_test.go` (uses of `WithSummaryInterval` and the summary assertion).
- API: **BREAKING**. `WithSummaryInterval` is removed, and callers delete the option.
- Behaviour: **BREAKING**. There are no more periodic summary logs or log records. Hosts that want aggregated activity use the OpenTelemetry metrics, or count runs in the per-task success and error callbacks.
- Dependencies: depends on `replace-zerolog-with-slog`. This change edits the scheduler-lifecycle and telemetry requirements as that change leaves them, and touches the same log calls.
- Coordination: `tidy-public-api` lands after this change and no longer mentions `WithSummaryInterval`.

### Migration

| Before | After |
|---|---|
| `New(WithSummaryInterval(time.Minute))` | `New()`; delete the option |
| Read the "Task summary" log line | Use the `crunner.task.runs` counter (attribute `crunner.run.outcome`), `crunner.task.skips` and `crunner.task.retries` through `WithMeterProvider`, or count in `WithSuccessCallback`/`WithErrorCallback` |
