# Proposal

## Why

All scheduler state lives in memory, so a process restart loses where every task was. A task registered again starts fresh, and a large backfill that was halfway done starts over at `NotBefore`. There is also no place to record which windows ran and with what result. A pluggable state store lets a scheduler resume each task from its last successful window and gives callers a hook for a log of runs.

## What Changes

- Add a `StateStore` interface with three methods: `Load` (a task's saved state), `Record` (saves a task's state and passes a run record in one call) and `Delete` (removes a task's saved state).
- The scheduler always has a store. `WithStateStore(store)` replaces the default, an in-memory store created by `NewMemoryStateStore()` that keeps only each task's latest state and no run log. `WithStateStore(nil)` keeps the default. Callers who want a run log provide a store that writes the run records.
- Saved state holds where the task's next window starts (covered-until), its counts, its last run times and the text of its last error.
- A task's saved state is loaded when the task is first scheduled (at registration on a running scheduler, or at Start), in the main loop and bounded by the schedule timeout. A task's first window then starts at its saved covered-until point; only a task without saved state starts at `NotBefore` (when backfilling) or now. Saved state is always used, even if the schedule changed; a task that really changed should be registered under a new ID.
- A failed load is handled like a schedule error: it is logged, the task is not scheduled, and loading is retried at the next Start. The scheduler never falls back to fresh state.
- After every run and every drift skip of a registered task, the scheduler calls `Record`. A failed save is logged and scheduling continues.
- **BREAKING (behaviour)**: replacing a task (registering an existing ID) no longer starts fresh. The new registration loads the saved state of that ID, so it continues from where the replaced task left off, with its counts restored. A replaced task's in-flight run is dropped, so its window runs again under the replacement.
- **BREAKING (API)**: `RemoveTask(id)` becomes `RemoveTask(ctx, id)`. It unregisters the task, then deletes its saved state through the store and returns the store's error if that fails (the task stays removed). A task that is not registered returns an error matching the new `ErrTaskNotFound`. Callers migrate with `RemoveTask(context.Background(), id)`. A run that finishes at the moment of removal can write its state back; this rare race is accepted and documented, along with the advice to call Stop, not RemoveTask, when a process should resume later.
- Stopping and starting the scheduler in the same process does not reload state, because memory is newer than the store.

## Capabilities

### New Capabilities
- `state-persistence`: the state store contract, loading and saving, the default in-memory store, and how removal and replacement affect saved state.

### Modified Capabilities
- `task-execution`: "Trigger windows" adds restored state as the first source for where a task's first window starts.
- `task-registration`: "Removing a task" takes a context, deletes saved state and reports an unknown ID with `ErrTaskNotFound`; "Replacing a task" continues from the saved state.

## Impact

- Code: `scheduler.go` (option, loading in `scheduleWindow`, saving in `handleRunResult` and the skip path, `RemoveTask`), a new `store.go` (interface, records, memory store), and tests including every existing `RemoveTask` call.
- API: additive `StateStore`, `TaskState`, `RunRecord`, `RunOutcome`, `WithStateStore`, `NewMemoryStateStore`, `ErrTaskNotFound`. **BREAKING**: the `RemoveTask` signature and the replacement behaviour above. There is no compatibility mode.
- Dependencies: none added. **Depends on `retain-failed-windows`**, which must be archived first: "covered until" means "the last successful window", and this change's "Trigger windows" delta builds on that one. `add-failure-suspension` depends on this change. It also overlaps textually with `add-concurrency-limit` (`skipRun`, the main loop).
- `add-cron-daemon` needs a small update afterwards: the daemon itself must ensure that a job whose schedule changed does not reuse saved state, for example with a task ID derived from the schedule, and its `RemoveTask` calls take a context.
