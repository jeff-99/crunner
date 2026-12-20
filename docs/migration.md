# Migration guide

crunner is pre-1.0, and the API changed before the first release. This page lists what changed and how to
update code written against earlier commits. [CHANGELOG.md](../CHANGELOG.md) lists the changes by release.

## Scheduler and schedules

| Before | After |
|---|---|
| `var s crunner.Scheduler = crunner.New(...)` | `s := crunner.New(...)`, a `*crunner.Scheduler`. The `Scheduler` interface is gone; define your own interface for what you use. |
| `crunner.SchedulerOption` was `func(*internalScheduler)` | `func(*Scheduler)` |
| `WithIntervalSchedule(5*time.Second)` | `Every(5*time.Second)`, which returns an `IntervalSchedule` |
| `WithCronSchedule("*/5 * * * *", loc, false)` | `Cron("*/5 * * * *", WithLocation(loc))` |
| `WithCronSchedule("* * * * * *", loc, true)` | `Cron("* * * * * *", WithLocation(loc), WithSeconds())` |
| `WithCronSchedule("CRON_TZ=Asia/Tokyo 0 9 * * *", loc, false)` | `Cron("CRON_TZ=Asia/Tokyo 0 9 * * *")`. A prefix combined with `WithLocation` is now an error instead of the prefix silently winning. |
| `ParseCron(spec, seconds)` to validate an expression | `Cron(spec, ...)` and check the error |
| `At(t)` returned a `Schedule` | `At(t)` returns an `OnceSchedule`; it is still accepted everywhere a `Schedule` is |

`Cron` also rejects an expression that can never match (31 February) and a time zone prefix without an
expression, which used to panic or fire in the year 1.

## Options

| Before | After |
|---|---|
| `WithDefaultOptions()` and the `SchedulingOptions` struct | Removed. Use the `With...` options. |
| `SchedulingOption` was `func(*SchedulingOptions)` | `func(*schedulingOptions) error`. An option checks its own argument, and `RegisterTask` reports every invalid option together, wrapping `ErrInvalidOption`. |
| A nil option panicked | A nil `SchedulingOption` makes `RegisterTask` return `ErrInvalidOption`; a nil `SchedulerOption` is ignored by `New`. |
| `WithLogger(zerolog.Logger)` | `WithLogger(*slog.Logger)`. A nil logger discards output. Wrap a zerolog logger with an existing slog-to-zerolog handler if you need to keep it. Durations are logged with `slog.Duration`, and the most verbose messages use the new `crunner.LevelTrace`. |
| `WithSummaryInterval(d)` | Removed, together with the periodic "Task summary" log. Use the OpenTelemetry metrics (`crunner.task.runs` by `crunner.run.outcome`, `crunner.task.skips`, `crunner.task.retries`) or count in `WithSuccessCallback` and `WithErrorCallback`. |

## Task snapshots, state and records

| Before | After |
|---|---|
| `info.Running`, `info.Queued`, `info.Suspended` | `info.Status`: `info.Status == crunner.StatusRunning`, `StatusQueued` or `StatusSuspended`. The other statuses are `StatusIdle`, `StatusWaiting`, `StatusPaused` and `StatusStalled`; `info.Problem` holds the error of a stalled task. |
| `info.LastRunTime`, `LastSuccessfulRunTime`, `LastErroredRunTime` | `info.LastRun`, `LastSuccess`, `LastFailure` (also on `Stats` and `TaskState`) |
| `info.SuccessfulCount`, `ErrorCount` | `info.Succeeded`, `Failed` |
| `TaskInfo` repeated the statistics | `TaskInfo` embeds `Stats`, so `info.Count` still works |
| `InvocationRecord.InvocationID`, `ExpectedTriggerTime`, `Started`, `Finished` | `ID`, `ExpectedAt`, `StartedAt`, `FinishedAt` |
| `crunner.Succeeded`, `Failed`, `Skipped` | `crunner.OutcomeSucceeded`, `OutcomeFailed`, `OutcomeSkipped`, plus `OutcomeAbandoned`; `Outcome` has a `String()` method |

The SQL column names did not change, except for additions (below).

## Custom state stores

- Handle `OutcomeAbandoned`: a retry that waited in the queue longer than `MaxDrift` allows is dropped, and the
  scheduler now saves the invocation's final outcome together with a record of the retry that did not run
  (the attempt number it would have had, no start or finish time).
- Honour the contract in the `StateStore` documentation: calls come from more than one goroutine, so the store
  must be safe for concurrent use, and `Delete` is called on the goroutine of the `RemoveTask` caller.
- `InvocationRecord` has a `Manual` field, true for a run started with `RunNow`.

## The SQL store

`sqlstore.New` migrates the schema when it is created. Two migrations are new, and both need DDL rights the
first time they run (see [sqlstore.md](sqlstore.md)):

- Migration 2 adds `invocation_id` and `attempt` to the invocation log; earlier rows have no invocation ID and
  attempt 1.
- Migration 3 adds a `manual` column; earlier rows are not manual.

A database migrated by a newer version of the library is refused.

## Behaviour changes to know about

- **Log levels.** Info and above report changes of state and never individual runs. A task that starts failing
  logs one warning (later failures log at debug), and its recovery logs at info; a skip streak and a backfill
  do the same. A panic still logs an error on every run. See [observability.md](observability.md).
- **A failed load of a task's saved state is retried** with a backoff of one second doubling to one minute,
  instead of leaving the task unscheduled until the next `Start`. The task still never runs from a guess.
- **`Stop(ctx)` honours its context** while the scheduler's main loop is busy, and a timed-out `Stop` leaves
  the scheduler stopping until the remaining work returns.
- **`RemoveTask` is final:** nothing of a removed task is written to the store afterwards.
- **A dropped retry saves its final outcome**, so a run limit reached that way survives a restart.
