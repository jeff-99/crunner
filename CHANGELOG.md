# Changelog

All notable changes are listed here. The project is pre-1.0: minor versions may contain breaking changes,
and they are marked **BREAKING**. See [docs/migration.md](docs/migration.md) for how to update.

## 0.1.0 - 2026-12-24

First public release.

### Added

- Trigger windows: every run receives the `[Start, End)` window it covers, with backfill of past windows and
  skipping of runs that start more than `MaxDrift` late.
- Interval (`Every`), cron (`Cron`, with `WithLocation` and `WithSeconds`) and one-time (`At`) schedules, and
  the `Schedule` interface for your own.
- State persistence: a `StateStore` interface, an in-memory default and the `sqlstore` package for
  PostgreSQL, SQL Server and SQLite.
- Per-task retry policy, tags, annotations, run limits, `NotBefore` and `NotAfter`, priorities and a limit on
  concurrent runs, and suspension after consecutive failures.
- OpenTelemetry traces, metrics and log records.
- `TaskInfo.Status` and `TaskInfo.Problem`, `Scheduler.Health` and `Health.Ready`, and the
  `crunner.store.errors` counter.
- `RunNow`, `Pause` and `Resume`, `Invocation.Manual` and a `manual` column in the SQL invocation log
  (schema migration 3).
- Failed loads of a task's saved state are retried with backoff.

### Changed (**BREAKING** with respect to the code before the first release)

- `New` returns `*Scheduler`; the `Scheduler` interface is removed.
- Schedules are built with `Every`, `Cron` and `At`, which return `IntervalSchedule`, `CronSchedule` and
  `OnceSchedule`. A `CRON_TZ=` or `TZ=` prefix combined with `WithLocation` is an error.
- `WithLogger` takes a `*slog.Logger`; zerolog is no longer a dependency. Log levels follow one rule:
  info and above report changes of state, not individual runs.
- `WithSummaryInterval` and the periodic summary log are removed.
- `SchedulingOption` returns an error, `SchedulingOptions` and `WithDefaultOptions` are gone, and a nil
  option is rejected.
- `TaskInfo.Status` replaces the `Running`, `Queued` and `Suspended` booleans. `TaskState`, `Stats` and
  `InvocationRecord` use the same names for the same facts, and the `Outcome` constants are prefixed.

### Fixed

- A cron expression that can never match, or a time zone prefix without an expression, is an error
  instead of a panic or a schedule that fires in the year 1.
- A task is scheduled once however `Start` and registration interleave.
- `Stop` honours its context while the scheduler's main loop is busy.
- A catch-up after downtime ends when the scheduler stops.
- A retry that was dropped in the queue saves its final outcome, so a run limit survives a restart.
- A removed task's late result cannot bring its state back.
- Concurrent construction of stores on one SQLite database no longer fails with `database is locked`.
