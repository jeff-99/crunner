# Tasks

## 1. Options

- [ ] 1.1 Add `WithMaxConsecutiveFailures(n)` to `scheduler.go` (default 10, negative values clamped to 0 in `New`) with a doc comment; verify with options tests for the default, a custom value and the clamp
- [ ] 1.2 Add `SuspendCallback` and `WithSuspendCallback(f)`, and `TaskInfo.Suspended` filled in by `publish`; verify with an options test and a snapshot test of a fresh task reporting not suspended

## 2. Failure count and suspension

- [ ] 2.1 Count consecutive failures in `handleRunResult` and reset them on success; verify with synctest tests for "Success resets the count", "Skips do not count" and "Limit 0 never suspends"
- [ ] 2.2 Suspend in `handleRunResult` when the limit is reached (no reschedule, publish, async callback counted in the wait group), and make `scheduleWindow` ignore suspended units; verify with synctest tests for "Caught-up task suspended", "Stuck backfill suspended", "Suspended across Stop and Start", "Removing a suspended task" and "Snapshot of a suspended task"
- [ ] 2.3 Verify the suspend callback with synctest tests for "Callback receives the failure", "Blocking callback" and "Stop waits for the callback"

## 3. Resuming

- [ ] 3.1 Verify "Resume a suspended backfill" and "Resume a suspended caught-up task" with synctest tests that register the same ID again, and "Restart resumes a suspended task" with a new scheduler sharing the store; verify that `go test -race ./...` passes

## 4. Documentation

- [ ] 4.1 Document suspension on `WithMaxConsecutiveFailures` and `WithSuspendCallback`, including that re-registering the ID resumes the task; verify with `go doc`

## Workflow follow-up

- Archive after `retain-failed-windows` and `add-state-store`.
