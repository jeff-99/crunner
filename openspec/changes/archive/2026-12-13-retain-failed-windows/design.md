# Design

## Context

`schedulingUnit` keeps `coveredUntil`, the start of the next window, and `hasRun`, which makes it the reference passed to `Schedule.Next`. `handleRunResult` sets `coveredUntil = TriggerWindowEnd` and `hasRun = true` after every run, successful or not. Drift skips already merge a window into the next one through `scheduleWindow(su, &skippedEnd)`, which keeps the start and moves the end forward. `scheduleWindow` marks a run as backfilling when the task has backfill enabled and its window ends in the past, and fires it immediately. See proposal.md for the motivation.

## Goals / Non-Goals

**Goals:**
- A window counts as covered only after a successful run, both while the scheduler runs and across Stop and Start in one process.
- Every window boundary still comes from `Schedule.Next` with a reference that is a previous window end, as the schedules spec requires.

**Non-Goals:**
- Limiting window growth or the number of retries (`add-failure-suspension`).
- Configurable or increasing retry delays.
- Persisting coverage across process restarts (`add-state-store`).

## Decisions

### Only success advances `coveredUntil`
`handleRunResult` sets `coveredUntil = TriggerWindowEnd` and `hasRun = true` only when the run succeeded. A failed run leaves both untouched, so the window start stays where it was. No new unit fields are needed for coverage.

### A caught-up failure is a silent skip
After a failed run of a task that is not backfilling, `handleRunResult` calls `scheduleWindow(su, &failedEnd)` with the failed window's end. This is the path a drift skip already takes: it keeps the window start and moves the end forward to the first point of the schedule after now. It does not go through `skipRun`, so no skip callback is called and `consecutiveSkips` (the priority boost from `add-concurrency-limit`) is not touched.

*Alternative:* advance the end by exactly one step. Rejected: it needs a second field to remember the reference and, for a failed run longer than a step, produces a window that is already late.

### A backfill failure repeats the window
After a failed run of a backfilling task nothing changes, so `scheduleWindow` computes the same window again. A unit flag `retryPending`, set by `handleRunResult` and cleared by `scheduleWindow`, makes the timer fire after `backfillRetryDelay` (500 ms constant) instead of at once. Backfilling runs are never skipped for drift, so the delay never causes a skip. The retry is *due* after the delay and goes through the ready queue like any other run, so a full slot can delay it further.

*Alternative:* use the schedule step as the delay. Rejected: for long intervals a backfill would stall for hours on one failure.

### Cancelled runs are failures
A run cancelled by its timeout or by Stop returns an error (normally `ctx.Err()`), so the error path above covers it. A result that arrives after Stop is already discarded today, so its window remains open. After a Stop and Start in the same process, `scheduleWindow` computes the window from the unchanged `coveredUntil` again.

## Risks / Trade-offs

- [A caught-up task that keeps failing gets an ever larger window, and a task that loads data for its window may then fail because the window is too large] → `add-failure-suspension` suspends the task after 10 consecutive failures by default. Documented on `TriggerMetadata`.
- [A backfill stuck on a permanently failing window retries every 500 ms] → Bounded by `add-failure-suspension`. Until that change lands, it retries indefinitely. Documented on `WithBackfill`.
- [Tests and callers that expect a failed window to be dropped] → BREAKING behaviour, stated in the proposal. Affected tests are updated to the new behaviour. There is no compatibility option.

## Migration Plan

No API change and no compatibility mode. Callers that depend on failed windows being dropped must handle the repeated or larger windows in their task.
