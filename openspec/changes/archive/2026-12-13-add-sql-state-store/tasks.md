# Tasks

## 1. Package and dialects

- [x] 1.1 Create `sqlstore/` with `Dialect`, the `Postgres`, `SQLServer` and `SQLite` values (placeholders, DDL, time encoding), `Option`, `WithTablePrefix`, `WithoutInvocationLog` and `WithoutMigrations`; verify with unit tests of the generated DDL and placeholders per dialect, and that `go list -deps ./sqlstore` contains no driver
- [x] 1.2 Implement `New` and the `NewPostgresStore`, `NewSQLServerStore` and `NewSQLiteStore` shortcuts with prefix validation; verify with SQLite tests for "Custom prefix", "Unsafe prefix" and "Shortcut"

## 2. Migrations and store operations

- [x] 2.1 Implement the migration runner (migrations table, ordered list with version 1, one transaction per migration, refusal of unknown versions, recovery when another instance applied a migration first) and `WithoutMigrations`; verify with SQLite tests for "Fresh database", "Existing schema is kept", "Pending migration is applied" (using a test-only second migration), "Schema from a newer version", "Concurrent startup", "Current schema" and "Outdated schema"
- [x] 2.2 Implement `Load`, `Record` (update-then-insert of state plus the invocation, in one transaction) and `Delete`; verify with SQLite tests for "Round trip", "Zero times", "Unknown task", "Invocation stored", "Log turned off", "Delete" and "Cancelled context"
- [x] 2.3 Verify "Failed record leaves nothing half-written" with a test that makes the invocation insert fail (for example by dropping the invocation table) and checks that the state was not changed

## 3. All dialects

- [x] 3.1 Add testcontainers-based PostgreSQL and SQL Server fixtures that skip when Docker is unavailable, and run the shared store test suite against all three dialects; verify "Each dialect" and "No DDL rights" (with a PostgreSQL role that may not create tables), and the migration scenarios on every dialect
- [x] 3.2 Verify "Resume after a restart" end to end with a scheduler on SQLite, and run `go test -race ./...` with all tests passing

## 4. Documentation

- [x] 4.1 Add package documentation (choosing a dialect and driver, the shortcut constructors, migrations and DDL rights, `WithoutMigrations`, a pruning query for the invocation log, single writer per task ID) and a runnable SQLite example; verify with `go vet ./...` and `go test ./...` that the example compiles and its output matches

## Workflow follow-up

- Archive the change after review.
