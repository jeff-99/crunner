# Tasks

## 1. Deduplicate scheduling requests

- [ ] 1.1 In the schedule-request case of `mainLoop`, ignore a request whose unit is already `owned[id]` and trace it; verify with an in-package test that sends the same registered unit on `newTaskCh` twice while running and observes a single timer and, with `testing/synctest`, that each window runs once (scenario "Duplicate scheduling request")
- [ ] 1.2 Add a test that reproduces the original interleaving through the public API: pause `RegisterTask` after its unit is stored (for example in a `slog` handler that blocks on the "Task registered" record), call Start, wait until the first run is executing and blocked, then release the registration; verify no window runs twice (scenario "Start racing a registration"); confirm the test fails without 1.1
- [ ] 1.3 Verify that a Stop and Start cycle schedules every registered task again, and that replacing a task still schedules the replacement (scenario "Restart schedules the task again"; existing replacement tests)

## 2. Specification

- [ ] 2.1 Rename any test that still refers to periodic summaries to the snapshot-reader scenario; add a race-detector test where tasks complete runs while goroutines call `Task` and `ScheduledTasks` (scenario "Task snapshots read while runs complete"); verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
