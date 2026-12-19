# Design

## Context

After `replace-zerolog-with-slog`, `remove-summary-logging` and `tidy-public-api`, `scheduler.go` has about 60 log calls:
- 38 at `LevelTrace`, all internal (main loop, channels, timers).
- 4 at debug: run succeeded, timer armed, schedule exhausted, plus "annotation ignored" in `invocation.go`.
- 1 at info: task completed.
- 9 at warn: drift skip, retry attempt failed, retry dropped, trigger time in the past, Stop gave up waiting, Start/Stop in the wrong state, registration racing Stop, OpenTelemetry gauge registration failed.
- 9 at error: run failed or panicked, schedule failed (twice), suspension, state load, save and delete failed, internal negative fireAfter.

The failed-run error is logged on the run's goroutine. The streak counters it would need, `consecutiveFailures` (updated in `applyOutcome`) and `consecutiveSkips` (incremented in `skipRun`, reset in `startRun`), live on the main loop. So does `backfilling`, which `scheduleWindow` sets for each window.

## Goals / Non-Goals

**Goals:**
- Info and above report changes of state only, so their volume is independent of how often tasks run.
- An operator reading info logs can tell what the scheduler is doing and which tasks are unhealthy.

**Non-Goals:**
- Pinning levels in the spec. Levels are a guideline recorded here. Only the "no per-run output at info" property is specified.
- Changing the OpenTelemetry log records, metrics or spans. Those are a structured pipeline that backends aggregate, and the telemetry spec keeps one error record per failed run.
- Changing messages or attributes beyond what the new transitions need.
- Changing trace messages.

## Decisions

### Level policy

| Level | Rule | Messages |
|---|---|---|
| Error | The scheduler cannot do its job for a task, or a task has a bug | schedule failed to compute (both sites); state load, save or delete failed; task suspended; task panicked (every time, with stack); negative fireAfter (internal bug) |
| Warn | Off-plan but handled, logged once per occurrence of a state change | task started failing; task started skipping; retry dropped; Stop gave up waiting; OpenTelemetry gauge registration failed |
| Info | Lifecycle, rare by design | scheduler started (`tasks` = count) and stopped; task registered; task replaced; task removed; backfill started (`from`); backfill caught up (`from`, `to`); task recovered (`failures`); skips ended (`skipped`); task completed |
| Debug | Per run | run succeeded; run failed again within a streak; run skipped again within a streak; retry attempt failed and will be retried; trigger time passed, firing now; timer armed; schedule exhausted; annotation ignored; Start/Stop in the wrong state; registration racing Stop |
| Trace | Internals | unchanged |

### Failure transitions are logged on the main loop
The non-panic "Task execution failed" call moves from the run goroutine into `applyOutcome`, which already updates `consecutiveFailures`. After the update:
- `consecutiveFailures == 1` logs warn "Task started failing", with the error.
- Higher values log debug "Task failed", with the error and the streak count.
- A success with a previous count above 0 logs info "Task recovered", with `failures` = that count.

`abandonRetry` also goes through `applyOutcome`, so a dropped retry is counted the same way. Considered: keeping the log in the goroutine and reading the counter there. That is a data race, because the counter is owned by the main loop.

### Panics keep an error on every run
The goroutine keeps logging an error with the stack for a `*PanicError`, because a panic is a bug that should not be hidden after the first one. `applyOutcome` still counts it in the streak, so the warn and recover transitions stay consistent.

### Skip transitions
`skipRun` logs warn "Task run skipped due to excessive drift" when `consecutiveSkips` becomes 1, and debug for later skips. `startRun` logs info "Task runs again after skips", with `skipped` = the count, before it resets `consecutiveSkips`. The skip streak is reset when a run starts (that's how `consecutiveSkips` already works), not when a run starts on time. A task that overruns every period therefore alternates: one warn, then an info when its next run starts. That's still bounded by run starts, so the volume stays bounded too.

### Backfill transitions
`scheduleWindow` logs info "Task backfilling" with `from` = the window start, when `backfilling` changes from false to true. It logs info "Task caught up" with `from` and `to` = the covered-until point, when it changes back. The backfill start is kept in a new unit field `backfillFrom`. Considered: counting windows. The range is enough, and it needs no counter.

### Lifecycle messages
- `Start` logs info "Scheduler started", with the number of registered tasks.
- `Stop` logs info "Scheduler stopped" once the scheduler is idle. The give-up path keeps its warn.
- `RegisterTask` logs info "Task registered" or "Task replaced".
- `RemoveTask` logs info "Task removed".

Registration is rare in normal use. A host that re-registers many tasks on every reload gets one info line per task, which is the change it asked for.

## Risks / Trade-offs

- [Hosts that alert on "Task execution failed" at error will see far fewer errors] → It's marked BREAKING. Per-run errors are still available through the error callback, the `crunner.task.runs` metric by outcome, spans, OpenTelemetry log records and debug logs.
- [Failure and skip streaks are not persisted, so after a restart a task that was already failing logs warn again] → That is a useful signal after a restart, and it's consistent with suspension not being persisted.
- [Many tasks registered at once produce many info lines] → It's bounded by registrations, not runs.
