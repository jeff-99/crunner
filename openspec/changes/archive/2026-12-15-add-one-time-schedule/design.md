## Context

`scheduleWindow` calls `Schedule.Next` with the window start (covered-until) and a reference time: `nil` for a task that has never covered a window, otherwise the previous window end or the covered-until point. On any schedule error it logs at error level and leaves the unit registered but unscheduled. After a drift skip or a failed run on a caught-up task, `scheduleWindow` calls `Next` repeatedly, each time with the previous result, until the returned time is in the future, so "is there another run?" is answered by the next `Next` call.

`add-run-limits` adds task completion: stop scheduling, drop the unit from memory on the main loop, keep saved state and the run log, call the completed callback.

## Goals / Non-Goals

**Goals:**
- One-time schedule with the same window semantics as other schedules.
- A general, schedule-level way to end a task, reusable by user schedules.
- Exhaustion that survives a restart.

**Non-Goals:**
- Changing the meaning of other schedule errors.
- Run limits on recurring schedules (`add-run-limits`).
- Retrying a failed one-time run within the process.

## Decisions

- **`At(t).Next` is exhausted when the reference time is not before `t`.** It returns `t` when the reference is `nil` or before `t`, and `ErrNoMoreRuns` otherwise. The reference time is the covered-until point or a previous window end, so exhaustion follows what was actually covered, not whether something ran. This keeps the `Schedule` interface unchanged. Alternative: exhausted whenever `lastRun != nil`: rejected, a restored task whose run failed or was cut off has a reference time too and would never run.
- **Completion reuses the `add-run-limits` path.** `ErrNoMoreRuns` completes the task: it is removed on the main loop with `CompareAndDelete`, `StateStore.Delete` is not called, the removed callback is not called, and the completed callback receives `CompletedScheduleExhausted`. A one-time task therefore leaves its run record behind, and nothing is lost by it completing.
- **Completion is derived from saved state.** Re-registering a one-time task whose window ending at `t` is covered completes it again without a run (and calls the completed callback again, which must be idempotent). Registering a new `At(t2)` with `t2 > t` under the same ID runs a window [t, t2).
- **A skipped one-time run completes the task.** The skip loop asks `Next` with the skipped window end as reference, which is not before `t`, so the task completes after the skip callback. The skip is recorded and covered-until does not move, so after a restart the window is due again and is skipped or run by the normal drift rules. Users wanting "run whenever possible" set a large MaxDrift.
- **A failed one-time run completes the task in the process.** For a caught-up task a failed window is merged into the next one, and a one-time schedule has none. The failure is recorded (error callback, run log, counts) and covered-until does not move, so the window runs again after a restart or re-registration, as for any uncovered window. No in-process retry. Alternative: retry like backfill: rejected for now, it needs a retry policy that does not exist.
- **The first window never starts after it ends.** For a `t` already in the past with no saved state, the window start (registration time) would be after `t`. The scheduler clamps the start to the end, giving an empty window [t, t). With backfill the window is [NotBefore, t) as normal.
- **Validation:** `oneTimeSchedule.validate` rejects a zero time with `ErrInvalidSchedule`, using the existing `validatable` hook.

## Risks / Trade-offs

- [A failed one-time run is not retried in the process] → documented; it runs again on the next restart or registration because its window is still uncovered.
- [The completed callback fires again after each restart for a task that finished earlier] → same as `add-run-limits`; documented, callbacks must be idempotent.
- [Users relying on "any schedule error keeps task registered"] → only the new sentinel changes behaviour.
- [Empty window for a past `t` surprises tasks that process the window range] → documented; use backfill with NotBefore for a real range.
