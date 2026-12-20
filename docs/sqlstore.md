# The SQL store

`sqlstore` is a `crunner.StateStore` for PostgreSQL, SQL Server and SQLite. It saves each task's progress, so
that a task resumes from its last successful window after a restart, and it keeps a log of every invocation.

The host opens the database with the driver of its choice and passes the `*sql.DB`. The package only imports
`database/sql`, so it adds no driver to your build.

```go
db, err := sql.Open("pgx", dsn)                       // github.com/jackc/pgx/v5/stdlib
store, err := sqlstore.NewPostgresStore(ctx, db)      // or NewSQLServerStore, NewSQLiteStore
scheduler := crunner.New(crunner.WithStateStore(store))
```

`sqlstore.New(ctx, db, dialect, opts...)` takes a `sqlstore.Postgres`, `sqlstore.SQLServer` or `sqlstore.SQLite`
dialect; the three constructors are shortcuts.

## Schema

Two tables hold the data, both with a prefix (default `crunner_`, set with `WithTablePrefix`; letters, digits
and underscores only):

| Table | Contents |
|---|---|
| `<prefix>task_state` | One row per task ID: tags (JSON), `covered_until`, run, success and error counts, last run, success and error times, last error text |
| `<prefix>invocations` | One row per recorded attempt: task ID, tags and annotations (JSON), window start and end, `expected_at`, `outcome`, `error`, `started_at`, `finished_at`, `skipped_at`, `recorded_at`, `invocation_id`, `attempt`, `manual` |
| `<prefix>schema_migrations` | The applied migration versions |

Times are stored in UTC: `TIMESTAMPTZ` on PostgreSQL, `DATETIME2(6)` on SQL Server and fixed-width RFC 3339
text on SQLite. `outcome` is one of `succeeded`, `failed`, `skipped` or `abandoned`. An abandoned row is a
retry that was dropped before it started: it has no start or finish time. `Record` writes the state and the
invocation row in one transaction; `Delete` removes the task's state and keeps its invocation history.

## Migrations and privileges

`New` runs the versioned migrations: a fresh database gets the whole schema, an existing one only what it
lacks, and a database migrated by a newer version of the library is refused.

| Version | Adds |
|---|---|
| 1 | The two tables and their indexes |
| 2 | `invocation_id` and `attempt` on the invocation log; earlier rows have no invocation ID and attempt 1 |
| 3 | `manual`, true for an invocation started with `RunNow`; earlier rows are not manual |

Migrations need DDL rights while they run. If the application's runtime connection has none, run `New` once
with a privileged connection, for example in a deploy step, and use `WithoutMigrations` afterwards: the store
then only checks that the schema is current and fails if it is not.

Several stores starting at the same time on one database are safe: the one that loses a race waits for the
other to finish, until its context ends.

## Retention

The store never deletes invocations, so the log grows. Prune it yourself, for example nightly:

```sql
DELETE FROM crunner_invocations WHERE recorded_at < <cutoff>;
```

or turn the log off with `WithoutInvocationLog`, in which case only the state is saved. The state table has one
row per task and does not grow.

## One writer per task ID

Saving state is an update followed by an insert when no row existed. That is correct while a single
scheduler writes a given task ID. Two processes scheduling the same ID against one database overwrite each
other's progress. crunner does not coordinate instances.

## Connections

Every `Record`, `Load` and `Delete` is a short transaction, and the scheduler waits for each one on its main
loop, so keep the database close and the pool healthy: a slow store delays every task. `Load` and `Record`
are bounded by the scheduler's schedule timeout (one minute by default, `WithScheduleTimeout`) and fail when it
passes; `Delete` runs with the context you pass to `RemoveTask`. For SQLite, set a busy timeout so that the scheduler and your own queries can share the file, for
example `file:app.db?_pragma=busy_timeout(5000)`; the sample program does.

## When the database is down

See [operations.md](operations.md): a failed load stalls the task and is retried with backoff, a failed save is
logged and counted while the scheduler continues from its own memory, and `Scheduler.Health` shows the failures.
