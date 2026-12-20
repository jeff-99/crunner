# Tasks

## 1. Cancellation check

- [ ] 1.1 Add a failing test first: a custom schedule that advances one second per call, a task with saved state far in the past so that catch-up takes millions of calls, and a `Stop` while it runs, measured in real time; confirm it blocks on `main` (scenario "Stop during catch-up")
- [ ] 1.2 Check the scheduler context in every iteration of the catch-up loop and make `scheduleWindow` return quietly when it ends for that reason; verify 1.1 passes
- [ ] 1.3 Verify with a recording logger and the OpenTelemetry harness that a catch-up ended by a stop logs no error and records no schedule failure, and that the next Start schedules the task (scenario "Stop during catch-up is not a failure")
- [ ] 1.4 Verify the existing catch-up tests pass unchanged (scenario "Catch-up without a stop is unchanged"), and that `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
