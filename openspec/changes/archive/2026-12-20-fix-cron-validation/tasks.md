# Tasks

## 1. Constructor validation

- [x] 1.1 In `Cron`, reject a `CRON_TZ=`/`TZ=` prefix with an empty zone name or with nothing after the first space, before calling the parser; verify with tests for `CRON_TZ=UTC`, `TZ=UTC`, `CRON_TZ=UTC ` and `CRON_TZ= 0 9 * * *` that each returns an error and none panics (scenarios "Prefix without an expression" and "Prefix without a time zone name")
- [x] 1.2 In `Cron`, after parsing, reject an expression whose first match from now in the schedule's location is the zero time; verify with tests that `0 0 31 2 *` is rejected and `0 0 29 2 *` is accepted with a non-zero next run (scenarios "Expression that never matches" and "Leap day is accepted")

## 2. Next

- [x] 2.1 Make `CronSchedule.Next` return an error when the parser returns the zero time; verify with an in-package test that builds a `CronSchedule` around a parsed `0 0 29 2 *` and asks for the next run from 2096-03-01 (scenario "Computing the next run SHALL return an error"), and that registering such a schedule never schedules year 1

## 3. Documentation and integration

- [x] 3.1 Document in the `Cron` comment the five-year search window and that a leap-day expression asked about near 2100 can be rejected; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
