# Proposal

## Why

crunner's public API still has rough edges left over from its extraction out of datahub-engine, and the features added since then followed the existing patterns instead of fixing them:
- `New` returns the `Scheduler` interface, and `SchedulerOption` is `func(*internalScheduler)`, which puts an unexported type in a public signature. Every method added to `Scheduler` breaks anyone who implements it, for example in a mock.
- Schedules are built with `WithCronSchedule` and `WithIntervalSchedule`. These look like functional options but aren't. They return the unexported `cronSchedule` and `intervalSchedule` types, which callers can't name, while `At` returns the bare `Schedule` interface.
- `ParseCron` leaks `github.com/robfig/cron/v3`'s `cron.Schedule` into the public API.
- `SchedulingOptions` is an exported struct that callers never need: options are set through `With*` functions. It mixes pointer-for-unset fields (`*time.Time`, `*int`, `*time.Duration`, `*RetryPolicy`) with pointer-to-func callbacks (`*SuccessCallback`, `*ErrorCallback`, `*SkipCallback`, `*RemovedCallback`, `*CompletedCallback`). The pointers only exist so that `validate.go` can tell an explicit nil callback apart from a missing one. `WithDefaultOptions()` returns this struct rather than an option.
- Options cannot report an error, so validation of individual options happens far from the option that caused it.
- `TaskInfo`, `TaskState`, `Stats`, `Invocation` and `InvocationRecord` describe the same facts with different names (`LastRunTime` vs `LastRun`, `SuccessfulCount` vs `Succeeded`, `ExpectedTriggerTime` vs `ExpectedAt`).
- The `Outcome` constants (`Succeeded`, `Failed`, `Skipped`) are unprefixed and have no `String()`, unlike `CompletionReason`.
- A cron time zone can be set two ways, a `CRON_TZ=`/`TZ=` prefix and the location argument, and the prefix silently wins when both are given.
- Several exported identifiers have no doc comment.

These rough edges should be fixed before v1.0.0, while breaking changes are still cheap. The guideline throughout is "accept interfaces, return structs": constructors return concrete types with exported fields, and only the parameters that the scheduler consumes are interfaces.

## What Changes

### Scheduler
- **BREAKING**: `Scheduler` becomes a concrete struct, and `New(opts ...SchedulerOption) *Scheduler` returns it. The `Scheduler` interface is removed; callers that need one define their own. `SchedulerOption` becomes `func(*Scheduler)`. Its methods, their behaviour and the scheduler options are unchanged.

### Schedules
- **BREAKING**: replace `WithIntervalSchedule(d)` with `Every(d time.Duration) IntervalSchedule`. `IntervalSchedule` is a struct with the exported field `Interval`.
- **BREAKING**: replace `WithCronSchedule(spec, loc, includeSeconds)` with `Cron(spec string, opts ...CronOption) (CronSchedule, error)`. It takes the options `WithLocation(*time.Location)` and `WithSeconds()`. `CronSchedule` exports the fields it was built from (`Spec`, `Location`, `Seconds`) and keeps the parsed expression unexported. Without `WithLocation`, or with a nil location, the local time zone is used, as today.
- **BREAKING**: `At(t)` returns the concrete `OnceSchedule`, with the exported field `At`, instead of `Schedule`.
- **BREAKING** (behaviour): `Cron` returns an error when the expression has a `CRON_TZ=` or `TZ=` prefix and `WithLocation` is also given, instead of silently letting the prefix win. A prefix without `WithLocation` still sets the time zone.
- **BREAKING**: `ParseCron` becomes unexported, so the `robfig/cron` type is no longer part of the API.
- `RegisterTask` keeps accepting the `Schedule` interface. The three schedule types implement it with value receivers, so the scheduler stores a copy, and changing a schedule value after registration does not affect the task. A zero `CronSchedule` (a struct literal that wasn't built with `Cron`) is rejected at registration with `ErrInvalidSchedule`, like a non-positive `IntervalSchedule` and a zero `OnceSchedule` are today.

### Scheduling options
- **BREAKING**: `SchedulingOptions` becomes unexported, and `WithDefaultOptions()` is removed.
- **BREAKING**: `SchedulingOption` becomes `func(*schedulingOptions) error`. Each option validates its own argument and returns an error. A nil callback, `WithMaxRuns(n <= 0)`, a negative `WithMaxDrift` and an invalid `RetryPolicy` are reported by the option itself. `RegisterTask` applies every option, wraps each error with `ErrInvalidOption`, and still reports all problems together with any cross-option and schedule problems. The rejected registrations are the same as today.
- Callbacks are stored as plain funcs internally. This is no longer visible in the API.

### Consistent names
- **BREAKING**: `TaskInfo`, `TaskState` and `Stats` use the same names for the same facts: `Count`, `Succeeded`, `Failed`, `LastRun`, `LastSuccess`, `LastFailure`, `LastError`. `TaskInfo` embeds `Stats` instead of repeating the fields. `TaskState.LastError` stays a string.
- **BREAKING**: `InvocationRecord` uses the same names as `InvocationInfo`: `ID` (was `InvocationID`), `ExpectedAt` (was `ExpectedTriggerTime`), `StartedAt`, `FinishedAt` and `SkippedAt`.
- **BREAKING**: the `Outcome` constants become `OutcomeSucceeded`, `OutcomeFailed` and `OutcomeSkipped`, and `Outcome` gets a `String()` method.

### Documentation
- Every exported identifier gets a doc comment.

No other behaviour changes. The only behaviour change is that `Cron` now rejects a `CRON_TZ=`/`TZ=` prefix combined with `WithLocation`.

## Capabilities

### New Capabilities

### Modified Capabilities
- `schedules`: the interval, cron and one-time schedule requirements describe the new constructors and their concrete return types. Cron options replace positional parameters, and a time-zone prefix combined with a location option is an error. All other text of the requirements (reference time is the previous window end, default time zone, first-run handling) is unchanged.
- `task-registration`: registration validation also rejects a zero cron schedule. Option problems are reported by the options and still surface as `ErrInvalidOption` from `RegisterTask`, together with all other problems.

## Impact

- Code: `scheduler.go` (scheduler struct, options, validation entry point), `schedule.go`, `validate.go`, `invocation.go`, `store.go`, `retry.go`, `telemetry.go`, `sqlstore/store.go` (field and constant renames), all tests, `example_test.go` and `examples/`.
- **BREAKING**: every caller that builds a scheduler or schedules, keeps a `Scheduler` value, writes a `StateStore`, or reads `TaskInfo`, `TaskState`, `Stats`, `InvocationRecord` or `Outcome` must update. See the migration table.
- **BREAKING** (behaviour): `Cron` rejects a `CRON_TZ=`/`TZ=` prefix combined with `WithLocation`.
- `sqlstore` follows the field renames in Go only. Column names and the schema are unchanged, so no migration is needed.
- Dependencies on other changes:
  - `replace-zerolog-with-slog` and `remove-summary-logging` must merge first. They change `WithLogger` and remove `WithSummaryInterval`. This change rebases onto them and doesn't touch logging.
- Coordination with other changes:
  - `replace-robfig-cron-parser` can swap the parser without touching the API, because `ParseCron` becomes unexported and `CronSchedule` keeps its parsed form unexported.
  - `add-cron-daemon` consumes the library and must follow the new names.

### Migration

| Before | After |
|---|---|
| `var s crunner.Scheduler = crunner.New(...)` | `s := crunner.New(...)` (`*crunner.Scheduler`) |
| `WithIntervalSchedule(5*time.Second)` | `Every(5*time.Second)` |
| `WithCronSchedule("*/5 * * * *", loc, false)` | `Cron("*/5 * * * *", WithLocation(loc))` |
| `WithCronSchedule("* * * * * *", loc, true)` | `Cron("* * * * * *", WithLocation(loc), WithSeconds())` |
| `WithCronSchedule("CRON_TZ=Asia/Tokyo 0 9 * * *", loc, false)` | `Cron("CRON_TZ=Asia/Tokyo 0 9 * * *")` |
| `ParseCron(spec, s)` to validate | `Cron(spec, ...)` and check the error |
| `WithDefaultOptions()` / `SchedulingOptions` | removed; use `With*` options |
| `info.LastRunTime`, `LastSuccessfulRunTime`, `LastErroredRunTime` | `info.LastRun`, `LastSuccess`, `LastFailure` |
| `info.SuccessfulCount`, `ErrorCount` | `info.Succeeded`, `Failed` |
| `rec.InvocationID`, `ExpectedTriggerTime`, `Started`, `Finished` | `rec.ID`, `ExpectedAt`, `StartedAt`, `FinishedAt` |
| `crunner.Succeeded` / `Failed` / `Skipped` | `crunner.OutcomeSucceeded` / `OutcomeFailed` / `OutcomeSkipped` |
