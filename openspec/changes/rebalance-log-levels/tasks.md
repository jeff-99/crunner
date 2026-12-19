# Tasks

## 0. Preconditions

- [ ] 0.1 Rebase onto `change/tidy-public-api` (or `main` once the earlier changes have merged); verify `go build ./...` passes

## 1. Failure and skip transitions

- [ ] 1.1 Move the non-panic failed-run log from the run goroutine into `applyOutcome`: warn "Task started failing" when `consecutiveFailures` becomes 1, debug "Task failed" for later failures, and info "Task recovered" (attribute `failures`) for a success after failures; keep the panic error with stack in the goroutine; verify with a `testing/synctest` test with a recording handler at info level: a task every 250 ms that fails 5 times and then succeeds yields exactly one warn and one info for it (scenario "A failing task logs its state changes, not every run"), and a panicking task logs an error for each panic
- [ ] 1.2 In `skipRun`, log warn for the first skip of a streak and debug for later ones; in `startRun`, log info "Task runs again after skips" (attribute `skipped`) before resetting `consecutiveSkips`; verify with a `testing/synctest` test where a task overruns several periods with a small MaxDrift: one warn when skipping starts and one info when a run starts again
- [ ] 1.3 Move "Task attempt failed; retrying" to debug; verify a task with a retry policy that fails once and then succeeds logs nothing at info level or above except lifecycle records

## 2. Lifecycle and backfill messages

- [ ] 2.1 Log info "Scheduler started" (attribute `tasks`) in `Start` and "Scheduler stopped" in `Stop` once idle; log info "Task registered" or "Task replaced" in `RegisterTask` and "Task removed" in `RemoveTask`; verify with a `testing/synctest` test (scenario "No periodic output"): start, a 250 ms task for one minute, then stop gives exactly those three records at info or above
- [ ] 2.2 Add a `backfillFrom` field and log info "Task backfilling" (attribute `from`) when `scheduleWindow` switches `backfilling` on, and "Task caught up" (attributes `from`, `to`) when it switches it off; verify with a `testing/synctest` test of an interval task with backfill and NotBefore 100 seconds in the past: one record of each
- [ ] 2.3 Move to debug: "Normal task's expected trigger time is in the past", Start/Stop in the wrong state, and "Scheduler context done, cannot schedule newly registered task"; verify `go build ./...` and that the existing Start/Stop tests pass

## 3. Integration

- [ ] 3.1 Update tests that assert on the old levels or messages (for example the telemetry parity test and any test matching "Task execution failed" on the slog handler); verify that the OpenTelemetry log record tests pass unchanged
- [ ] 3.2 Verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
