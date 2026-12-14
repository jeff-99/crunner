# Proposal

## Why

The state store (`add-state-store`) only ships an in-memory implementation, so a process restart still loses every task's progress unless the host writes its own store. Most hosts already run a relational database. A SQL-backed store that works with the databases they use (PostgreSQL, SQL Server and SQLite) gives restart continuity and a queryable invocation log without custom code.

## What Changes

- Add the package `github.com/jeff-99/crunner/sqlstore` with a `Store` that implements `crunner.StateStore` on top of a `*sql.DB` supplied by the host.
- Dialects `sqlstore.Postgres`, `sqlstore.SQLServer` and `sqlstore.SQLite` cover the differences in placeholders, column types, time storage and DDL. The package only imports `database/sql`; the host opens the database with a driver of its choice, so crunner adds no driver to the host's build.
- `sqlstore.New(ctx, db, dialect, options...)` runs the store's schema migrations and returns the store. Migrations are versioned and recorded in a `<prefix>schema_migrations` table, so a fresh database gets the whole schema, an existing one only the migrations it lacks, and a schema from a newer crunner is refused. Running them needs DDL rights at that moment; `WithoutMigrations()` skips them and only checks that the schema is current.
- Shortcuts `sqlstore.NewPostgresStore`, `NewSQLServerStore` and `NewSQLiteStore` take `(ctx, db, options...)` and are the same as `New` with the matching dialect.
- Two tables: one row per task with its saved state (`<prefix>task_state`), and one row per invocation (`<prefix>invocations`) holding the `InvocationRecord` including tags and annotations. `Record` writes both in one transaction.
- Options: `WithTablePrefix(p)` (default `crunner_`, letters, digits and underscores only), `WithoutInvocationLog()` to persist state only and `WithoutMigrations()`.
- There is no built-in retention: the invocation table grows until the host prunes it. The docs give an example query.
- `Delete` removes a task's state and keeps its invocation history.

## Capabilities

### New Capabilities
- `sql-state-store`: the SQL-backed state store, its dialects, schema creation, what is persisted, and its options.

### Modified Capabilities

## Impact

- Code: a new `sqlstore/` package (store, dialects, schema) and its tests. No change to the root package.
- API: additive only (`sqlstore.New`, `Store`, `Dialect`, the three dialect values, two options). No breaking changes.
- Dependencies: none for importing applications. Test-only dependencies in `go.mod`: a pure-Go SQLite driver (`modernc.org/sqlite`), the PostgreSQL driver (`github.com/jackc/pgx/v5`), the SQL Server driver (`github.com/microsoft/go-mssqldb`), and `github.com/testcontainers/testcontainers-go` with its PostgreSQL and SQL Server modules, which start real databases in Docker. This is a deliberate exception to the "avoid third-party dependencies" guideline, limited to tests. Tests that need Docker are skipped when Docker is not available.
- Depends on: `add-state-store` and `add-task-metadata`, both implemented and archived.
- Out of scope: downgrading a schema, other databases (MySQL), retention, several scheduler instances sharing one task ID, and querying the log through the `StateStore` interface.
