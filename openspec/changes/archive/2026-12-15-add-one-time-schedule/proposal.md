## Why

crunner only offers recurring schedules (`intervalSchedule`, `cronSchedule` in `schedule.go`). Running a task once at a given time (a gap with gocron v2's `OneTimeJob`) currently requires a custom `Schedule` that has no clean way to say "no more runs": returning an error is logged as a failure and leaves the task registered but never scheduled again (`scheduleWindow` in `scheduler.go`).

## What Changes

- Add a one-time schedule constructor `At(t time.Time) Schedule` that triggers exactly once at `t`. A zero `t` is rejected at registration.
- Add an exported sentinel error `ErrNoMoreRuns` that any `Schedule` may return from `Next` to signal it is exhausted.
- The scheduler treats `ErrNoMoreRuns` as normal completion, the same completion that `add-run-limits` introduces: the task stops, is dropped from memory, keeps its saved state and run log, and its completed callback is called with the new reason `CompletedScheduleExhausted`. No error is logged. Other schedule errors keep today's behaviour.
- A one-time task is exhausted once its window ending at `t` is covered, so completion also holds across restarts: re-registering it after it succeeded completes it again without a run.
- The single run's window is [registration time (or NotBefore when backfilling), `t`). A `t` already in the past fires immediately, is subject to MaxDrift like any late run, and its window is empty ([t, t)) without backfill.

## Capabilities

### New Capabilities

### Modified Capabilities
- `schedules`: adds the one-time schedule and the "no more runs" signal for pluggable schedules.
- `task-execution`: adds completion of a task whose schedule is exhausted.

## Impact

- `schedule.go`: new `At` constructor, `oneTimeSchedule` type with `validate`, `ErrNoMoreRuns`.
- `scheduler.go`: `scheduleWindow` handles `ErrNoMoreRuns` through the completion helper from `add-run-limits`; the first window's start is never after its end.
- Not breaking: purely additive API. Custom schedules that already return errors are unaffected unless they return `ErrNoMoreRuns`.
- Dependencies: **requires `add-run-limits`** (completion helper, completed callback, `CompletionReason`, history kept on completion). It adds the reason `CompletedScheduleExhausted` to the type that change introduces. If `tidy-public-api` lands first, follow its constructor naming (it already proposes `Every`/`Cron`; `At` matches).
