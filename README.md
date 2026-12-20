# crunner

[![Go Reference](https://pkg.go.dev/badge/github.com/jeff-99/crunner.svg)](https://pkg.go.dev/github.com/jeff-99/crunner)
[![CI](https://github.com/jeff-99/crunner/actions/workflows/ci.yml/badge.svg)](https://github.com/jeff-99/crunner/actions/workflows/ci.yml)

An in-process task scheduler for Go in which **every run knows the span of time it is responsible for**.

Most schedulers call a function at a time. crunner hands each invocation a window, `[Start, End)`: it starts
where the task's last successful window ended and ends at the next point of its schedule. That is what you
need when a job processes a period of data, and when "run at 02:00" is not enough: you also need to know what
happens to the periods in between when the process was down, the job ran long, or a run failed.

```go
scheduler := crunner.New()

err := scheduler.RegisterTask(
	func(ctx context.Context, inv *crunner.Invocation) error {
		w := inv.Window() // the span of time this run covers
		return export(ctx, w.Start, w.End)
	},
	crunner.Every(time.Hour),
	crunner.WithID("hourly-export"),
)
if err != nil {
	log.Fatal(err)
}

if err := scheduler.Start(ctx); err != nil {
	log.Fatal(err)
}
defer func() {
	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = scheduler.Stop(stopCtx)
}()
```

## Install

```sh
go get github.com/jeff-99/crunner
```

crunner needs the Go version in `go.mod` (currently 1.26.1) or newer. It is **pre-1.0**: the API may still
change, and [CHANGELOG.md](CHANGELOG.md) and [docs/migration.md](docs/migration.md) list the changes.

## What it does

- **Contiguous windows.** Each window starts where the last successful one ended, so in normal operation a
  period of time is neither missed nor handled twice, and a failed window stays open until it succeeds.
- **Catch-up and skipping.** With `WithBackfill` and `WithNotBefore` a task runs every missed window once.
  A run that starts more than `MaxDrift` late is skipped, and its window is merged into the next run.
- **Restart where you left off.** A `StateStore` saves progress. The `sqlstore` package keeps it in
  PostgreSQL, SQL Server or SQLite; the default store is in memory.
- **Schedules.** `Every` for intervals, `Cron` for cron expressions with time zones, `At` for one-time runs,
  or your own `Schedule`.
- **Per-task controls.** Retries with backoff, run limits, `NotBefore` and `NotAfter`, priorities, a limit on
  concurrent runs, tags and annotations, suspension after consecutive failures, and `RunNow`, `Pause` and
  `Resume`.
- **Observability.** OpenTelemetry traces, metrics and log records, a `*slog.Logger`, task snapshots with a
  status, and a health snapshot for a readiness probe.

Persistence is one option away:

```go
db, _ := sql.Open("pgx", dsn) // any database/sql driver for the dialect
store, err := sqlstore.NewPostgresStore(ctx, db)
scheduler := crunner.New(crunner.WithStateStore(store))
```

## How windows behave

An interval task of 10 seconds runs for `[0s, 10s)` at 10s, `[10s, 20s)` at 20s, and so on. If the process is
down from 32s to 95s and the task has a `MaxDrift` of 2 seconds, the first run after the restart is late, so
it is skipped and its window is merged into the next one: the task runs once at 100s for `[30s, 100s)`.
With backfill, each missed window would run once instead. The guide
[Windows, skips and backfill](docs/windows-skips-and-backfill.md) walks through every situation with
timelines: overruns, queueing, restarts, failures, retries and run limits.

## Is crunner the right tool?

Use crunner when the work is defined by **contiguous windows of time**, and you need to catch up on missed
windows, skip runs that start too late, and resume after a restart, inside one process.

- If you only need to call a function at times, and do not care about the periods between runs, a plain cron
  runner such as [robfig/cron](https://github.com/robfig/cron) (which crunner uses to parse cron expressions)
  or a job scheduler such as [gocron](https://github.com/go-co-op/gocron) may be simpler. Check their
  documentation for what they offer.
- If you need to run jobs across several machines or process a queue of background work, you want a
  distributed system, such as a Redis-backed queue like [Asynq](https://github.com/hibiken/asynq). crunner
  does not coordinate instances.

## Scope

crunner runs inside one process and expects **one writer per task ID**. Two processes that schedule the same
ID against one store overwrite each other's progress. Delivery is at-least-once per window: after a crash,
the window that was not saved runs again, so tasks should be idempotent for a range of time. See
[docs/operations.md](docs/operations.md).

## Documentation

| Guide | |
|---|---|
| [Windows, skips and backfill](docs/windows-skips-and-backfill.md) | What runs, what is skipped and what is caught up |
| [Operating crunner](docs/operations.md) | Restarts, a failing state store, tuning, limits and scale |
| [The SQL store](docs/sqlstore.md) | Schema, migrations, privileges, retention |
| [Observability](docs/observability.md) | Logs, OpenTelemetry, Prometheus, a readiness probe |
| [Testing your tasks](docs/testing.md) | Testing time-dependent code with `testing/synctest` |
| [Benchmarks](docs/benchmarks.md) | How many tasks one scheduler handles |
| [Migration guide](docs/migration.md) | Updating between pre-1.0 versions |

The API reference is on [pkg.go.dev](https://pkg.go.dev/github.com/jeff-99/crunner). Behaviour is specified in
`openspec/specs/`.

## Contributing

Issues and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities
privately, as described in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
