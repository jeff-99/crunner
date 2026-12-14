# Tasks

## 1. Store API and memory store

- [x] 1.1 Add `store.go` with `TaskState`, `RunOutcome`, `RunRecord` and `StateStore` (doc comments: at-least-once, idempotent windows, one `Record` call per run or skip, the store must respect its context), and verify that `go vet` passes
- [x] 1.2 Implement the memory store (state only, no log) with `Load`, `Record` and `Delete`, and `NewMemoryStateStore()`; verify with unit tests: a load before any record reports not found, `Record` then `Load` returns the state, delete removes it, and concurrent use passes under `-race`
- [x] 1.3 Add `WithStateStore(store)` (nil keeps the default) with a doc comment on main-loop I/O and the cooperative timeout, and the sentinel `ErrTaskNotFound`; verify with an options test that the default store is the memory store and that nil keeps it

## 2. Restoring state

- [x] 2.1 Load state in `scheduleWindow` on the first schedule of a unit (the `restored` flag), restore coverage, counts, times, last error and the summary baselines, then publish; verify with synctest tests for "Resume after a process restart" and "Not loaded before first schedule"
- [x] 2.2 Verify with synctest tests that saved state takes precedence over NotBefore and that a failed window is covered again: "Halfway backfill resumes", "Failed backfill window runs again", "Failed caught-up window runs again after a quick restart" and "Failed caught-up window after a long downtime"
- [x] 2.3 Handle a load error like a schedule error (log, no timer, `NextRunTime` zero, retried at the next Start); verify with a failing test store for "Load error keeps the task unscheduled" and "Retried at next Start"
- [x] 2.4 Verify "Stop and Start in the same process" with a task that keeps its progress across Stop and Start

## 3. Recording

- [x] 3.1 Call `Record` in `handleRunResult` for registered units only, with a context bounded by the schedule timeout; verify with a recording test store and synctest tests for "Successful run recorded", "Error record", "State after a failure" and "Removed task not recorded"
- [x] 3.2 Call `Record` in the skip path with a skipped record; verify with a synctest test for "Skip recorded"
- [x] 3.3 Log and continue on a `Record` error; verify with a failing test store for "Save error does not stop the task"

## 4. Removal and replacement

- [x] 4.1 Change `RemoveTask` to `RemoveTask(ctx, id)` that unregisters, invokes the removed callback and deletes through the store, returning `ErrTaskNotFound` or the wrapped store error; update every existing call to pass a context; document the removal race and the advice to use Stop for restarts; verify with tests for "Removal deletes saved state", "Removal while idle", "Removed task starts fresh", "Delete failure" and "Remove unknown task" (`errors.Is` with `ErrTaskNotFound`)
- [x] 4.2 Verify that replacement continues from saved state with tests for "Overwrite keeps saved state", "Redeploy continues a backfill" and "Replacement while running"; update existing replacement tests that expected a fresh start

## 5. Integration

- [x] 5.1 Verify that the full suite passes with the default store, and run `go test -race ./...` with every test passing
- [x] 5.2 Add an `Example` in `example_test.go` that runs a backfill, stops partway, and resumes on a new scheduler with the same store; verify that `go test` checks its output

## Workflow follow-up

- Archive after `retain-failed-windows`, and before `add-failure-suspension`.
- Update `add-cron-daemon` so the daemon handles "a different schedule must not reuse state" itself (for example with a schedule-derived task ID) and passes a context to `RemoveTask`.
