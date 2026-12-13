# Design

## Context

Per-task state lives in `schedulingUnit` and belongs to the main loop. `handleRunResult` records a run and calls `scheduleTask`. Start sends every registered unit to the loop through `newTaskCh`, which schedules it. A replacement creates a new unit in `RegisterTask` (atomic swap in the `tasks` map); the old unit's timer is released by the loop and its in-flight result is dropped by `isRegistered`. This design assumes `retain-failed-windows` (success-only coverage, backfill retries) and `add-state-store` (a new unit loads its window progress from the store when it is first scheduled). See proposal.md for the motivation and the specs for the behaviour.

## Goals / Non-Goals

**Goals:**
- Suspension and the failure count are handled by the main loop, without new locks.

**Non-Goals:**
- Persisting suspension or the failure count (`add-state-store` keeps both in memory only).
- A `ResumeTask` API, back-off, or a per-task failure limit.

## Decisions

### Failure count and suspension in `handleRunResult`
A new unit field `consecutiveFailures` goes up on a failed result and is set to 0 on success. The skip path doesn't touch it. After recording the result, if `MaxConsecutiveFailures > 0` and the count has reached it, the loop sets `suspended = true`, clears `nextRun`, publishes, starts the suspend callback in a goroutine counted in `s.wg` (so Stop waits for it), and returns without calling `scheduleTask`. A suspended unit stays in `owned` without a timer.

### Start and scheduling skip suspended units
`scheduleWindow` returns at once for a suspended unit. Start still sends every registered unit to the loop, so this single check covers Stop and Start. A suspended unit is never queued (`add-concurrency-limit`), because it never has a timer.

### Failure limit and suspend callback on the scheduler
`SuspendCallback func(ctx context.Context, taskID string, meta TriggerMetadata, err error)` is stored on `internalScheduler` through `WithSuspendCallback`. `ctx` is the scheduler context, as for other callbacks. `meta` is a copy of the failed run's metadata. The limit is a scheduler option with the default 10, clamped to 0 or more in `New` like `queueSize`, so there is no per-task option and no registration validation. A scheduler-level callback fits the purpose (alerting), and the per-task callbacks stay as they are.

### Resuming is an ordinary registration
Nothing special happens for a suspended task: registering the same ID creates a fresh unit with `consecutiveFailures = 0` and `suspended = false`, which loads its progress from the state store when it is first scheduled. Because a failed run leaves `CoveredUntil` unchanged and the store saves it after every run, the new unit's first window covers the failed span. The old, suspended unit is released like any replaced unit.

## Risks / Trade-offs

- [A task that fails while some dependency is down gets suspended and doesn't recover on its own when the dependency comes back] → This is the intended trade-off. Callers who want a task to keep retrying pass `WithMaxConsecutiveFailures(0)`. The suspend callback makes the suspension visible.
- [One limit for all tasks, so a task that is expected to fail often gets suspended too] → Raise or disable the limit for the whole scheduler, or run such tasks on a separate scheduler.

## Migration Plan

No compatibility mode. Schedulers whose tasks must never be suspended need `WithMaxConsecutiveFailures(0)`.
