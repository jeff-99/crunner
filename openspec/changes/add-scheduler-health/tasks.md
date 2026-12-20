# Tasks

## 1. Status

- [ ] 1.1 Add the `TaskStatus` type with `StatusIdle`, `StatusWaiting`, `StatusQueued`, `StatusRunning`, `StatusSuspended` and `StatusStalled` and a `String()` method; derive the status in `publish` with the precedence from design.md; verify with a table test that covers each status and the precedence, and that `String()` returns the names (scenarios "Waiting", "Idle before start", "Running and queued", "Retry pending" and "Statuses have names")
- [ ] 1.2 Remove `TaskInfo.Running`, `Queued` and `Suspended`; update the gauge callbacks in `telemetry.go`, `example_test.go` and every test that reads them (`suspension_test.go`, `concurrency_test.go`, `scheduler_test.go`, `retry_test.go`) to compare `Status`; verify `go vet ./...` passes and the existing snapshot scenarios hold with the new wording (scenarios "After a successful run", "Run in progress", "Not yet scheduled", "After Stop", "Queued run", "After Stop with a queued run" and "Snapshot of a suspended task")

## 2. Task problems

- [ ] 2.1 Add `Problem error` to `TaskInfo`; set it where `scheduleWindow` fails to compute a window and where `restore` fails, publishing the status stalled, and clear it when a window is scheduled; verify with tests for a failing schedule and a failing store load, including that it is cleared after recovery and nil for every other status (scenarios "Schedule error", "Schedule error reported", "State load error reported", "Problem cleared" and "Healthy task")

## 3. Health

- [ ] 3.1 Add the `Health` type, `Scheduler.Health()` and `Health.Ready()`, counting the published snapshots per status into a map; verify with tests for an idle scheduler, a ready one and one with a stalled task (scenarios "Idle scheduler", "Ready scheduler", "Stalled task" and "Suspended tasks do not make it unready")
- [ ] 3.2 Count failed `Load`, `Record` and `Delete` calls in one helper that also stores the last error and its time; verify with a failing store that three failures are reported (scenario "Store failures counted")
- [ ] 3.3 Add the `crunner.store.errors` counter with an `operation` attribute and increment it from the same helper; verify with the OpenTelemetry test harness (scenarios "Failed record counted", "Failed load counted" and "Successful calls not counted")
- [ ] 3.4 Run `Health()` and `ScheduledTasks()` concurrently with running tasks under the race detector

## 4. Documentation and integration

- [ ] 4.1 Document `TaskStatus`, `TaskInfo.Problem`, `Health` and how to build a readiness probe from `Ready()` in the doc comments, add an `Example`, and add the migration from the three booleans to the proposal's table in the migration guide; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
