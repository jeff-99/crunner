## Context

`SchedulingOptions.NotAfter` exists but is unused. `scheduleWindow` computes the window end from `Schedule.Next`, and `restore` loads the saved state (`CoveredUntil`, `Count`) the first time a unit is scheduled. Run results arrive on the main loop in `handleRunResult`, which records the run and reschedules. `RemoveTask` unregisters a task, calls its removed callback and deletes its saved state; the run log is not touched by the scheduler.

## Goals / Non-Goals

**Goals:**
- Make NotAfter effective; add MaxRuns; stop scheduling finished tasks and free their memory.
- Never lose a finished task's saved state or run log because it finished.

**Non-Goals:**
- Cancelling an in-flight run when NotAfter passes (a run that started for a window ending at or before NotAfter finishes normally).
- Running the part of a merged window that lies before NotAfter.
- A scheduler API to delete the state of an unregistered task; the host owns the store and can call `Delete` itself.
- Per-window "last run" signal in metadata.

## Decisions

- **NotAfter compares against the window end** (the scheduled trigger time), inclusive. Window end is what identifies a run in crunner's model, and it is deterministic; actual start time is not.
- **Completion is derived, not stored.** After restoring state, `scheduleWindow` completes the unit when `MaxRuns > 0 && Count >= MaxRuns`, or when the computed window end is after NotAfter. Nothing new is written to the store, so `TaskState` and every store implementation stay unchanged. A re-registered ID completes again from its saved state, and raising MaxRuns or NotAfter continues the task. Alternative: persist a completed flag: rejected, it needs a schema change in every store and goes stale when limits change.
- **MaxRuns is the lifetime count.** It uses `Count`, which is persisted, so a restart does not hand a task another N runs. Counting executions rather than triggers means a drift skip does not consume budget.
- **The check runs in `scheduleWindow`,** before the timer is armed, for both limits. This covers backfill, which goes through the same path, and the first window after a restore. For MaxRuns the check also runs right after a run is recorded, because that is when the count changes.
- **Tail of a merged window is dropped.** A window merged forward by a skip, a failure or an outage that ends after NotAfter causes completion; the span before NotAfter is not run. Alternative: clamp the last window to the last schedule point at or before NotAfter and run it even if late: rejected, it adds an exception to the drift rules for a rare edge. The behaviour is documented.
- **Completion drops the unit from memory but never touches the store.** The unit is removed with `CompareAndDelete` on the main loop, so a replacement registered under the same ID in the meantime is not removed. `StateStore.Delete` is not called, so saved state and the run log stay; `RemoveTask` remains the only deletion path. Unlike suspension, a completed task is not kept registered: a host that creates tasks without end would otherwise leak memory.
- **Completed callback instead of the removed callback.** The removed callback keeps meaning "removed or replaced" and is not called on completion. `WithCompletedCallback` runs asynchronously like the skip callback (never blocks scheduling, `Stop` waits for it) and receives a `TaskInfo` snapshot and a `CompletionReason`. It is where a host that wants the history gone calls `store.Delete`.
- **The completed callback can fire again after a restart,** because a completed ID that is registered again is completed again from its saved state. Callbacks must be idempotent; this is documented.
- **Validation in `RegisterTask`** returns an error before touching `s.tasks`, so an invalid re-registration does not replace the existing task. NotAfter after NotBefore is already validated and is not changed.

## Risks / Trade-offs

- [Users passing `WithNotAfter` today without expecting an effect] → called out as a behaviour change in the proposal.
- [Failed runs count toward MaxRuns, including backfill retries of the same window, so one bad window can use up the budget] → documented; consecutive-failure suspension still applies.
- [The tail of a window merged across NotAfter is lost] → documented; hosts that cannot tolerate it should not combine NotAfter with MaxDrift-based skipping, or should use backfill.
- [Completed callback fires on every process start for tasks that finished earlier] → documented; the callback must be idempotent.
- [MemoryStateStore keeps one entry per task ID, so a host creating unbounded IDs still grows it] → the completed callback is the place to delete; not solved automatically.
