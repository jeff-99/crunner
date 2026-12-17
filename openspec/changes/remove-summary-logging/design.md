# Design

## Context

`mainLoop` in `scheduler.go` runs a `time.Ticker` at `summaryInterval`, which is 30 seconds by default and set with `WithSummaryInterval`. On each tick, `emitTaskSummaries` compares every task's counts with the `lastReported*` snapshot. For each task that ran since the last tick, it logs an info "Task summary" line and calls `telemetry.recordSummary`, which emits an OpenTelemetry log record with the run, success and error deltas. All of this runs on the main loop. Per-run logging is at debug for success and at error for failure, and the OpenTelemetry metrics count every invocation, skip and retry.

## Goals / Non-Goals

**Goals:**
- Remove the summary option, its ticker, its bookkeeping and its log output, both on the logger and as OpenTelemetry log records.
- Leave the host in charge of how it reports aggregated activity.

**Non-Goals:**
- Event hooks or any other new reporting API. The OpenTelemetry metrics and the per-task callbacks already cover this. The earlier version of this change proposed `WithHooks`, and it is dropped.
- Aggregating or rate-limiting repeated failure, retry or skip logs. A task that fails every 250 ms still logs one error line per run. This can be a separate change if needed.
- Changing per-run log levels.

## Decisions

- **Remove the summary outright rather than defaulting it off.** The project rules forbid opt-out flags for breaking changes, and an off-by-default option would keep the ticker, its bookkeeping and its API for a feature that the metrics already provide.
- **Point to metrics, not hooks.** `crunner.task.runs` (by `crunner.run.outcome`), `crunner.task.skips` and `crunner.task.retries` are aggregated counters, which is the right tool for high-frequency tasks: they cost the same at 4 runs per second as at 1 per day, and the host picks the export interval. Hosts without OpenTelemetry can count in `WithSuccessCallback` and `WithErrorCallback`. Considered: scheduler-wide `WithHooks` (the previous version of this change). It would be a third, overlapping way to observe runs, next to callbacks and telemetry.
- **Land after `replace-zerolog-with-slog`.** Both changes modify the "Scheduler construction" requirement and the telemetry log-record requirement and touch the same log calls. Writing the deltas against the slog version avoids two changes modifying the same requirement text from different bases.

## Risks / Trade-offs

- [Hosts that only read logs lose all info-level signs of healthy high-frequency tasks] → The migration table points them to metrics or callbacks. The behaviour change is marked BREAKING.
- [A failing high-frequency task still floods the error log] → This is unchanged by this change and called out as a non-goal.
