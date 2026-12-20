# Design

## Context

`handleRunResult` (and `handleRetry`, `abandonRetry`, `skipRun`) call `record`, which builds the task's state and calls `StateStore.Record` on the main loop. They check `isRegistered(su)` before calling it. `RemoveTask`, on the caller's goroutine, does `s.tasks.LoadAndDelete(id)` and then `stateStore.Delete(ctx, id)`. The registration check and the write are not atomic with respect to the unregistration and the delete: the loop can pass the check, `RemoveTask` can unregister and delete, and the loop's write then lands.

## Goals / Non-Goals

**Goals:**
- Once `RemoveTask` has unregistered a task, no write for it reaches the store, and its state is gone.

**Non-Goals:**
- Replacement. A replaced task keeps its saved state by design (the new registration resumes from it), and a late result of the old unit is already dropped because the old unit is no longer the registered one.
- Cancelling a run that is executing. It still finishes, and its callbacks run; only its write is dropped.

## Decisions

- **A per-unit mutex around "check registered, then write" and around "delete".** `record` locks the unit's store mutex, re-checks `isRegistered(su)`, writes, and unlocks. `RemoveTask`, after unregistering, locks the same mutex of the unit it removed, deletes the state, and unlocks. Either the write happens before the delete (and is deleted), or the delete happens first and the write sees the task unregistered and is skipped. The check moves from the callers into `record`, so every path is covered.
- **Per unit, not global.** A global store lock would make every `RemoveTask` and every record wait for each other. A per-unit lock only serialises the two operations that conflict.
- **The lock wait is not context-aware.** `RemoveTask` may wait for an in-flight write of that task, which is bounded by the schedule timeout. Making the wait cancellable would need a channel-based lock and gains little for a bounded wait.
- **Removed-callback and `Delete` order unchanged.** Unregistering, the callback and the delete keep their order.

## Risks / Trade-offs

- [The main loop holds the unit's lock during a slow store write, and `RemoveTask` waits for it] → Bounded by the schedule timeout, and only for the task being removed.
- [A new lock next to the main loop's single-owner discipline] → It protects store calls only, is taken last (never while another scheduler lock is held), and nothing inside it takes another lock.
