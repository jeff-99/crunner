# Tasks

## 1. Task problems

- [ ] 1.1 Add `Problem error` to `TaskInfo`; set it where `scheduleWindow` fails to compute a window and where `restore` fails, clear it when a window is scheduled; verify with tests for a failing schedule and a failing store load, including that it is cleared after recovery and nil for a waiting, running, queued and suspended task (scenarios "Schedule error reported", "State load error reported", "Problem cleared" and "Healthy task")

## 2. Health

- [ ] 2.1 Add the `Health` type, `Scheduler.Health()` and `Health.Ready()`, counting parked, suspended and paused tasks from the published snapshots (paused is zero until pausing exists); verify with tests for an idle scheduler, a ready one and one with a parked task (scenarios "Idle scheduler", "Ready scheduler", "Parked task" and "Suspended tasks counted")
- [ ] 2.2 Count failed `Load`, `Record` and `Delete` calls in one helper that also stores the last error and its time; verify with a failing store that three failures are reported (scenario "Store failures counted")
- [ ] 2.3 Add the `crunner.store.errors` counter with an `operation` attribute and increment it from the same helper; verify with the OpenTelemetry test harness (scenarios "Failed record counted", "Failed load counted" and "Successful calls not counted")
- [ ] 2.4 Run `Health()` and `ScheduledTasks()` concurrently with running tasks under the race detector

## 3. Documentation and integration

- [ ] 3.1 Document `TaskInfo.Problem`, `Health` and how to build a readiness probe from `Ready()` in the doc comments and add an `Example`; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
