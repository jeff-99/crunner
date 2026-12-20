# Design

## Context

`scheduleWindow` calls `restore` the first time a unit is scheduled in a run of the scheduler. `restore` loads the saved state through the store, bounded by the schedule timeout. On error it logs, sets the unit's next run to zero, publishes a snapshot, and returns false, so `scheduleWindow` returns without arming a timer. The unit stays in the main loop's `owned` map and in the registry, and nothing wakes it again until `Start` sends every registered unit once more.

## Goals / Non-Goals

**Goals:**
- A task whose load failed is scheduled when the store recovers, without the host doing anything.
- A failing store does not make the scheduler busy-loop or flood the log.

**Non-Goals:**
- A configurable backoff. The limits are fixed and can be made options later without breaking anyone.
- Falling back to fresh state. A task must never run from a guessed progress.

## Decisions

- **Backoff of 1 second doubling to 1 minute, reset on success.** It's short enough that a brief outage heals quickly and long enough not to hammer a store that is down. The delay is kept on the unit as `loadRetries`, not persisted.
- **Wake the main loop through a dedicated channel.** The retry is a `time.AfterFunc` that sends the unit on a `loadRetryCh`, which the main loop handles by calling `scheduleTask` again, exactly like a first request. A separate channel avoids the duplicate-request check of `fix-duplicate-initial-scheduling`, which would otherwise ignore a unit it already owns. A retry for a unit that is no longer the registered one is dropped, as for any stale event.
- **Stop and replacement cancel the retry.** The timer is stopped when the unit is released (Stop, removal or replacement) in the same place that stops a task's run timer, and a fired retry whose context is done is dropped.
- **Log levels follow the failure and recovery rule.** One error for the first failure after a success, debug for repeats, and info "Task state loaded" when a retry finally works, so a recovered outage is visible without a log line per attempt.

## Risks / Trade-offs

- [A store that stays down for hours means one attempt per minute per parked task, each bounded by the schedule timeout] → Acceptable; with many tasks the attempts are spread by the timers' own start times, and a persistent failure is exactly what the health snapshot of `add-scheduler-health` reports.
- [A host that wants a task to stay parked after a failed load has no way to] → That would mean running with progress unknown; the supported way to stop a task is removal.
