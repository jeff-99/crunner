# Design

## Context

Per-task state lives in `schedulingUnit` and belongs to the main loop. `scheduleWindow` decides where a task's windows start when `coveredUntil` is zero (`NotBefore` or now). `handleRunResult` records a run, and the skip path (`skipRun` once `add-concurrency-limit` lands) merges a skipped window. `RemoveTask` runs on the caller's goroutine and only deletes from the `tasks` map; the main loop notices on its own. This design assumes `retain-failed-windows`: `coveredUntil` only advances on success. See proposal.md for the motivation and `specs/state-persistence/spec.md` for the behaviour.

## Goals / Non-Goals

**Goals:**
- Loading and saving happen on the main loop, so they are strictly ordered for one task without locks.
- One code path: the scheduler always has a store, so there are no "is a store set?" branches.

**Non-Goals:**
- A file or database store in the library (the daemon brings its own), and a run log in the default store.
- Reading or querying the log through the `StateStore` interface.
- Schedule fingerprints, retention of old records, running several instances against one store, and perfect ordering between `RemoveTask` and a run that finishes at the same moment.

## Decisions

### Interface

```go
type TaskState struct {
    TaskID       string
    CoveredUntil time.Time // start of the next window
    Count, SuccessfulCount, ErrorCount int
    LastRunTime, LastSuccessfulRunTime, LastErroredRunTime time.Time
    LastError    string
}

type RunOutcome int // RunSucceeded, RunFailed, RunSkipped

type RunRecord struct {
    TaskID                 string
    WindowStart, WindowEnd time.Time
    ExpectedTriggerTime    time.Time
    Outcome                RunOutcome
    Error                  string
    Started, Finished      time.Time // executed runs
    SkippedAt              time.Time // skipped runs
}

type StateStore interface {
    Load(ctx context.Context, taskID string) (state TaskState, found bool, err error)
    Record(ctx context.Context, state TaskState, run RunRecord) error
    Delete(ctx context.Context, taskID string) error
}
```

Errors are stored as text, since error values can't be persisted reliably. A restored `LastError` becomes `errors.New(text)`. Progress is only `CoveredUntil`: a restore sets `hasRun` to true and computes the first window from it, so a window whose run failed is covered again under the ordinary drift rules (run at once if it is late by no more than `MaxDrift`, otherwise skipped and merged).

*Alternative:* separate `StateStore` and `RunLog` interfaces. Rejected for now, because a single `Record` call is what makes an atomic save possible. A store can still write the two to different places internally.

### Always a store, memory by default
`New` sets `stateStore = newMemoryStateStore()` before applying options, and `WithStateStore(nil)` leaves it. The memory store is a mutex-guarded map from task ID to `TaskState`; `Record` saves the state and ignores the run record. It never grows beyond one entry per task ID and keeps no log, so it is safe to leave on in a long-running process. A restart of the process loses it, which is exactly the behaviour without persistence.

Having the store always present means replacing a task continues from the old task's progress even without a custom store: the replacement is a new unit that loads the last recorded state of its ID.

### Loading in `scheduleWindow`
A unit field `restored bool` marks that the unit's state has been loaded or that there was nothing to load. When `restored` is false, `scheduleWindow` first calls `Load` with the context it already builds from `WithScheduleTimeout`:
- **found:** set `coveredUntil`, `hasRun`, the counts and the times in `meta`. Set the summary baselines (`lastReported*`) to the restored counts so the first summary doesn't report history as new runs. Then publish.
- **not found:** fall through to the existing `NotBefore`/now logic.
- **error:** log it, set `nextRun` to zero, publish and return without arming a timer, exactly like a `Schedule.Next` error. `restored` stays false, so the next Start tries again.

Because `restored` lives on the unit, a Stop and Start in the same process doesn't reload. A replacement is a new unit, so it loads.

The timeout is cooperative: a store that ignores its context can delay the main loop, and with it every other task and Stop. Stores are expected to be fast and to respect the context; this is documented on `WithStateStore`.

*Alternative:* load in `RegisterTask`. Rejected: it adds I/O and a needed context to registration, and the scheduler's own first-schedule point already decides where windows start.

### Recording on the main loop
`handleRunResult` calls `Record` after updating `meta` and coverage, and only when `isRegistered(su)` is true. The skip path calls it after the skip has been decided, with the unchanged state and a `RunSkipped` record. Both calls use a context bounded by the schedule timeout. On error the scheduler logs and continues with its in-memory state.

### `RemoveTask(ctx, id)` deletes directly
`RemoveTask` removes the unit from the `tasks` map (as today), invokes the removed callback, then calls `Delete` with the caller's context on the caller's goroutine. If `Delete` fails it returns an error wrapping the store's error; the task stays removed. An unknown ID returns an error wrapping the new sentinel `ErrTaskNotFound`, which lets callers tell it apart from a failed delete.

A run of the removed task that is finishing at that moment can still pass the `isRegistered` check just before the removal and call `Record` just after the delete, which brings the state back. That is accepted: the worst outcome is that a later registration of the same ID resumes from an old checkpoint instead of starting fresh, with nothing lost. It is documented on `RemoveTask` together with the advice to use `Stop`, not `RemoveTask`, when a process should resume later.

*Alternative:* route deletes through the main loop for strict ordering. Rejected: it needs a channel, separate paths for running, idle and stopping schedulers, and still doesn't order the map swap against the delete.

## Risks / Trade-offs

- [Store I/O on the main loop delays other tasks while a slow store responds, and Start with many tasks loads them one after another] → Bounded by the schedule timeout when the store respects its context, the same as `Schedule.Next`. Documented on `WithStateStore`.
- [A crash between a run finishing and `Record` returning reruns that window] → Tasks see each window at least once. Documented: tasks should be idempotent per window.
- [A failed save after a success means a restart reruns windows that already succeeded] → Logged. Same at-least-once guarantee.
- [A removed task's state can come back, or survive a failed delete] → A later registration of that ID resumes from it. Documented on `RemoveTask`.
- [Replacing a task now continues instead of starting fresh] → BREAKING, stated in the proposal. Use a new ID or `RemoveTask` first for a fresh start.
- [The default store forgets everything when the process exits] → That is the same as having no persistence. Callers who need persistence supply a store.

## Migration Plan

No compatibility mode. Callers change `RemoveTask(id)` to `RemoveTask(ctx, id)`, and callers that relied on a replacement starting fresh use a new ID or remove the task first. Lands after `retain-failed-windows`.
