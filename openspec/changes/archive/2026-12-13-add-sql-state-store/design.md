# Design

## Context

`crunner.StateStore` has three methods: `Load(ctx, taskID)`, `Record(ctx, TaskState, InvocationRecord)` and `Delete(ctx, taskID)`. The scheduler calls `Load` and `Record` on its main loop with a context bounded by the schedule timeout, so a store must be quick and respect its context. `Delete` runs on the caller of `RemoveTask`. One scheduler never calls the store concurrently for the same task, but different tasks and `RemoveTask` callers can overlap. See proposal.md for the motivation and the spec for the behaviour.

## Goals / Non-Goals

**Goals:**
- One implementation over `database/sql`, with dialects only for what really differs.
- No driver or other dependency for importing applications.

**Non-Goals:**
- Downgrading a schema, retention, MySQL, and several processes scheduling the same task ID.
- Query helpers for the invocation log.

## Decisions

### API

```go
package sqlstore

type Dialect struct{ /* unexported */ }

var (
    Postgres  Dialect
    SQLServer Dialect
    SQLite    Dialect
)

type Option func(*config)

func WithTablePrefix(prefix string) Option // default "crunner_"
func WithoutInvocationLog() Option
func WithoutMigrations() Option // only check that the schema is current

func New(ctx context.Context, db *sql.DB, dialect Dialect, opts ...Option) (*Store, error)

// Shortcuts for New with a fixed dialect.
func NewPostgresStore(ctx context.Context, db *sql.DB, opts ...Option) (*Store, error)
func NewSQLServerStore(ctx context.Context, db *sql.DB, opts ...Option) (*Store, error)
func NewSQLiteStore(ctx context.Context, db *sql.DB, opts ...Option) (*Store, error)

type Store struct{ /* unexported */ }
func (s *Store) Load(ctx context.Context, taskID string) (crunner.TaskState, bool, error)
func (s *Store) Record(ctx context.Context, state crunner.TaskState, inv crunner.InvocationRecord) error
func (s *Store) Delete(ctx context.Context, taskID string) error
```

`Dialect` is a struct with unexported fields, so only the three built-in dialects exist. Adding a database later is a change to this package, not a public interface to keep stable.

*Alternative:* an exported `Dialect` interface so hosts can add databases. Rejected for now: it freezes the internal shape before it's proven.

### What differs per dialect

| | PostgreSQL | SQL Server | SQLite |
|---|---|---|---|
| Placeholders | `$1, $2` | `@p1, @p2` | `?` |
| Time column | `TIMESTAMPTZ` | `DATETIME2(6)` holding UTC | `TEXT`, RFC 3339 with nanoseconds, UTC |
| Text column | `TEXT` | `NVARCHAR(MAX)`, task ID `NVARCHAR(255)` | `TEXT` |
| Auto-increment ID | `BIGINT GENERATED ALWAYS AS IDENTITY` | `BIGINT IDENTITY(1,1)` | `INTEGER PRIMARY KEY AUTOINCREMENT` |
| Create if missing | `CREATE TABLE IF NOT EXISTS`, `CREATE INDEX IF NOT EXISTS` | `IF OBJECT_ID(N'…', N'U') IS NULL CREATE TABLE …`, and the same check on `sys.indexes` | `CREATE TABLE IF NOT EXISTS`, `CREATE INDEX IF NOT EXISTS` |

A dialect is a small set of functions: a placeholder function, the DDL statements built from the prefix, and an encode and decode for time values. Everything else (queries, transactions, JSON encoding, the migration runner) is shared.

The shortcut constructors are one-line wrappers: `NewPostgresStore(ctx, db, opts...)` is `New(ctx, db, Postgres, opts...)`. They take a `*sql.DB`, not a DSN, because opening a database would need a driver import.

Times are always converted to UTC before writing and returned in UTC. SQLite stores them as fixed-width RFC 3339 text, so they sort correctly as strings. A zero time is stored as `NULL`.

### Schema

```
<prefix>task_state
  task_id                  text/nvarchar(255)  PRIMARY KEY
  tags                     text   -- JSON object, NULL when empty
  covered_until            time
  run_count, success_count, error_count   integer
  last_run_at, last_success_at, last_error_at   time NULL
  last_error               text NULL
  updated_at               time

<prefix>invocations
  id                       auto-increment PRIMARY KEY
  task_id                  text/nvarchar(255)
  tags                     text NULL   -- JSON object
  window_start, window_end, expected_at   time
  outcome                  text   -- 'succeeded' | 'failed' | 'skipped'
  error                    text NULL
  annotations              text NULL   -- JSON object
  started_at, finished_at, skipped_at   time NULL
  recorded_at              time
  INDEX (task_id, window_start)

<prefix>schema_migrations
  version                  integer PRIMARY KEY
  applied_at               time
```

Tags and annotations are JSON text, not native JSON types, so all three databases are handled the same way and hosts can still query them with their database's JSON functions. Outcome is stored as text so the log is readable without the Go constants.

### Saving state: update, then insert
`Record` runs in one transaction: `UPDATE … WHERE task_id = ?`, and if no row was affected, `INSERT`. It then inserts the invocation unless the log is off. This is identical for all three dialects and needs neither `ON CONFLICT` nor `MERGE`. It is safe because only one scheduler writes a given task ID (see Non-Goals).

*Alternative:* dialect-specific upserts (`ON CONFLICT` for Postgres and SQLite, `MERGE` for SQL Server). Rejected: three code paths for no gain under a single writer, and `MERGE` has known concurrency pitfalls.

### Migrations on construction
Migrations are an ordered list in Go, each with a version number and, per dialect, its DDL statements built from the prefix. Version 1 creates the state table, the invocation table and the index. A later schema change adds a version 2, and so on; a migration never edits an earlier one.

`New` validates the prefix against `^[A-Za-z0-9_]+$` before building any SQL, because table names can't be passed as parameters. Then, unless `WithoutMigrations` is set:
1. Create the migrations table if it is missing (create-if-missing DDL per dialect).
2. Read the applied versions. If any is higher than the library's latest, return an error: the database belongs to a newer crunner.
3. For each pending migration in order, run its statements and insert its version row in one transaction. Postgres and SQLite roll back DDL; SQL Server also does for the statements used here. A failure rolls the migration back and `New` returns the error.

**Concurrent startup** (for example a rolling deploy) can make two instances apply the same migration. The second one's insert of the version row hits the primary key and its transaction rolls back, including its DDL. When that happens `New` reads the applied versions again: if the version is now recorded, the migration counts as applied by someone else and `New` continues; otherwise it returns the error. This needs no database locks and the same code works on all three dialects.

With `WithoutMigrations`, `New` only reads the applied versions and returns an error if any known migration is missing or an unknown one is present; it creates nothing, so it works with a connection that has no DDL rights. If the migrations table doesn't exist, that counts as no migrations applied.

*Alternative:* take a database lock around the whole run (`pg_advisory_lock`, `sp_getapplock`). Rejected: three different lock mechanisms for a case the primary key already resolves.

### Testing
SQLite runs in every test run, using the pure-Go `modernc.org/sqlite` driver (no cgo) on a temporary file. PostgreSQL and SQL Server are started with testcontainers-go modules. When Docker is not available, those tests call `t.Skip`, so `go test ./...` still passes on a machine without Docker. One shared table-driven test suite runs against every available dialect, so all three are held to the same behaviour.

The drivers and testcontainers are imported only from `_test.go` files, so they appear in `go.mod` but are never compiled into importing applications.

## Risks / Trade-offs

- [The invocation table grows without limit] → Documented with an example `DELETE … WHERE recorded_at < …` query. `WithoutInvocationLog` turns the log off.
- [Migrations need DDL rights when the store is constructed] → Documented. Hosts without those rights at runtime run `New` once with a privileged connection, and use `WithoutMigrations` afterwards so construction only checks the schema.
- [A rolling deploy mixes crunner versions: an old instance meets a schema migrated by a newer one] → It refuses to start with a clear error, instead of writing into a schema it doesn't know.
- [Two processes scheduling the same task ID would overwrite each other's state] → Out of scope (distributed locking is a separate proposal). Documented.
- [testcontainers pulls a large dependency tree into `go.mod`] → Test-only. Importing applications never compile it.

## Migration Plan

Additive. Hosts opt in by creating a store and passing it with `crunner.WithStateStore`. Later schema changes ship as new migrations that run when the host upgrades crunner and restarts.
