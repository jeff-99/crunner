## 1. Schedule

- [x] 1.1 Add `ErrNoMoreRuns` and `oneTimeSchedule`/`At(t)` in `schedule.go` (exhausted when the reference time is not before `t`; `validate` rejects the zero time); verify with unit tests in `schedule_test.go` that `Next` returns `t` for a nil or earlier reference, `ErrNoMoreRuns` otherwise, and that the zero time fails registration with `ErrInvalidSchedule`
- [x] 1.2 Add doc comments for `At` and `ErrNoMoreRuns` describing window, drift, failure and restart behaviour; verify `go doc` shows them

## 2. Scheduler completion

Depends on `add-run-limits` task 2.1 (completion helper) and 2.5 (completed callback).

- [x] 2.1 Add `CompletedScheduleExhausted` to `CompletionReason`; in `scheduleWindow` treat `errors.Is(err, ErrNoMoreRuns)` as completion through the shared helper, at debug level and without logging an error; verify with a synctest test that a one-time task runs once, disappears from `ScheduledTasks`, calls the completed callback once with the new reason, never calls the removed callback, and the store sees no `Delete`
- [x] 2.2 Clamp the first window's start to its end when the schedule returned a time before it; verify with a synctest test that a past time within MaxDrift runs once with an empty window, and with backfill gets [NotBefore, t)
- [x] 2.3 Add synctest tests for a past time beyond MaxDrift (skip callback once, then completion), a failed one-time run (error recorded, no second run, covered-until unchanged), and a custom schedule returning a different error (task not rescheduled, still registered, error logged)
- [x] 2.4 Add restart tests with a shared store: a covered one-time task completes again without a run, an uncovered (failed) one runs again, and the same ID with a later time runs [t, t2); verify with `go test -race ./...`

## 3. Docs

- [x] 3.1 Add the one-time schedule and `ErrNoMoreRuns` to `docs/windows-skips-and-backfill.md` (windows, drift, failure and restart behaviour); verify the doc matches the tests
