# Tasks

## 0. Preconditions

- [ ] 0.1 Rebase onto `main` after `replace-zerolog-with-slog` and `remove-summary-logging` have merged; verify `go build ./...` passes before starting

## 1. Scheduler type

- [ ] 1.1 Rename `internalScheduler` to `Scheduler`, remove the `Scheduler` interface, make `New` return `*Scheduler` and `SchedulerOption` `func(*Scheduler)`; update tests, `example_test.go` and `examples/`; verify `go build ./...` and the scheduler-lifecycle tests pass unchanged in behaviour

## 2. Schedules

- [ ] 2.1 Rename `ParseCron` to `parseCron` (update `schedule_internal_test.go` too); verify `go doc github.com/jeff-99/crunner` no longer mentions `cron.Schedule`
- [ ] 2.2 Add `IntervalSchedule{Interval}` and `Every(d) IntervalSchedule` with a value-receiver `Next`, replacing `WithIntervalSchedule`; add a test that changing the caller's copy after registration does not change the task's interval; verify the interval tests pass
- [ ] 2.3 Add `CronSchedule{Spec, Location, Seconds, parsed}`, `CronOption`, `WithLocation`, `WithSeconds` and `Cron(spec, ...CronOption) (CronSchedule, error)`, replacing `WithCronSchedule` (a nil or missing location means `time.Local`); make `Next` return an error instead of panicking when `parsed` is nil; move the tests that build zero-value schedules to in-package tests; verify the `schedule_test.go` cases pass and add tests for: a 6-field spec without `WithSeconds` is an error, and the exported fields read back what `Cron` was given
- [ ] 2.4 Make `Cron` return an error when the spec has a `CRON_TZ=`/`TZ=` prefix and `WithLocation` was applied (also with nil); change the "prefix overrides the time zone" test to use no location option, and add a "prefix and location conflict" test
- [ ] 2.5 Add `OnceSchedule{At}` and make `At` return it; verify the one-time schedule tests pass
- [ ] 2.6 In `validateRegistration`, type-switch on the three built-in schedules (value and pointer) and reject a non-positive interval, a zero `At` and a `CronSchedule` with nil `parsed` with `ErrInvalidSchedule`; add a "zero cron schedule" case to `TestRegisterTaskValidation`

## 3. Scheduling options

- [ ] 3.1 Unexport `SchedulingOptions` as `schedulingOptions`, remove `WithDefaultOptions` (use an unexported `defaultSchedulingOptions()` in `RegisterTask`), and store callbacks as plain funcs; update all call sites; verify the callback tests (success, error, skip, removed, completed) pass
- [ ] 3.2 Change `SchedulingOption` to `func(*schedulingOptions) error`; make `With*Callback(nil)`, `WithMaxRuns(n <= 0)`, a negative `WithMaxDrift` and an invalid `RetryPolicy` return errors from the option; make `RegisterTask` apply every option, wrap each error with `ErrInvalidOption` and join them with the cross-option and schedule checks, which stay in `validateRegistration`; verify every existing `TestRegisterTaskValidation` case passes unchanged, and add the "omitted callback" and "several invalid options" cases
- [ ] 3.3 Verify a rejected registration still leaves an existing task with the same ID running (existing tests)

## 4. Consistent names

- [ ] 4.1 Rename the `TaskState` fields to `Count`, `Succeeded`, `Failed`, `LastRun`, `LastSuccess`, `LastFailure` and `LastError` (string); make `TaskInfo` embed `Stats` instead of repeating the fields; update `store.go`, `scheduler.go`, `telemetry.go`, `sqlstore/store.go` (Go field names only, no schema change) and all tests; verify `go test ./...`, including the `sqlstore` tests, passes
- [ ] 4.2 Rename the `InvocationRecord` fields to `ID`, `ExpectedAt`, `StartedAt`, `FinishedAt` and `SkippedAt`; update the store implementations and tests; verify the state-persistence and `sqlstore` tests pass
- [ ] 4.3 Rename the `Outcome` constants to `OutcomeSucceeded`, `OutcomeFailed` and `OutcomeSkipped` and add `Outcome.String()`; add a test for `String()`; verify the `sqlstore` outcome column values are unchanged

## 5. Documentation and integration

- [ ] 5.1 Add or update the doc comments on every exported identifier, including `WithID`, `WithNotBefore`, `WithSuccessCallback`, `WithErrorCallback`, `SimpleTask`, `Outcome` and the new schedule types (the `CronSchedule` comment must say that changing its fields does not re-parse); verify that `go doc -all github.com/jeff-99/crunner` shows no undocumented exported identifier
- [ ] 5.2 Verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
