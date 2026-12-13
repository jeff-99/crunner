# Tasks

## 1. Coverage tracking

- [ ] 1.1 In `handleRunResult`, advance `coveredUntil` and `hasRun` only on success; after a failure of a non-backfilling task, call `scheduleWindow(su, &failedEnd)` without `skipRun`; verify that the existing suite passes except tests that assert windows after a failed run
- [ ] 1.2 Add the `backfillRetryDelay` constant (500 ms) and the `retryPending` flag so a failed backfilling run is retried after the delay with the same window; verify with a unit test of `scheduleWindow` after a failed backfill run reporting the same window and a 500 ms delay
- [ ] 1.3 Update existing tests that assumed a failed window is dropped so that they expect the new behaviour, and verify that `go test -race ./...` passes

## 2. Behaviour tests (synctest)

- [ ] 2.1 Test "Failed window merged into the next", "Window grows while runs keep failing", "Success closes the window" and "Long failing run" by recording each run's window
- [ ] 2.2 Test "Panicking run", "First run fails" and "Failure does not call the skip callback"
- [ ] 2.3 Test "Failure followed by drift" with MaxDrift 5 seconds and a skip at 37s
- [ ] 2.4 Test "Backfill run fails", "Backfill continues after a successful retry" and "Retries are not skipped for drift" by recording run windows and times
- [ ] 2.5 Test "Run cut off by Stop is covered again after Start" with a task that returns `ctx.Err()` on cancellation

## 3. Documentation

- [ ] 3.1 Update the doc comments of `TriggerMetadata` (window boundaries after a failure) and `WithBackfill` (failed windows retried every 500 ms), and verify with `go doc` that both describe the new behaviour

## Workflow follow-up

- Archive this change before `add-failure-suspension` and `add-state-store`.
