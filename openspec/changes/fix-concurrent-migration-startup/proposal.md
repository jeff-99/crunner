# Proposal

## Why

The "Failing and concurrent migrations" requirement says several stores starting at the same time on the same database SHALL all succeed. `TestConcurrentStartup/sqlite` breaks that: in repeated runs it failed about 3 times in 20 with `sqlstore: create migrations table: database is locked (5) (SQLITE_BUSY)`, in the Docker-free run as well. It has so far been treated as a flaky test. It is a bug in `migrate`.

`migrate` tolerates losing the race to create the migrations table by reading the table after a failed `CREATE`: if the read works, another instance won. When the other connection is still creating the table, the read fails too, because the table does not exist yet, and `migrate` returns the original error. SQLite can also return `SQLITE_BUSY` immediately under WAL, without waiting for the configured busy timeout, when a read transaction tries to become a writer, so the timeout does not cover it. Two applications starting together against one SQLite file, or one application opening several stores, can fail to start for no good reason.

## What Changes

- `migrate` retries creating the migrations table, and applying a migration, when the failure is contention that another instance's work will resolve, with a short backoff, until it succeeds or the caller's context ends.
- Errors that are not contention, such as missing privileges, are still returned at once.
- The error names the operation, and wraps both the contention error and the context's error when the wait ran out.
- No API changes, no schema change.

## Capabilities

### New Capabilities

### Modified Capabilities
- `sql-state-store`: "Failing and concurrent migrations" adds that contention is waited out, and a scenario that holds under SQLite's immediate-busy behaviour.

## Impact

- Code: `sqlstore/migrations.go`, a small per-dialect classification of contention errors in `sqlstore/dialect.go`, and `sqlstore/store_test.go`.
- Behaviour: concurrent construction no longer fails sporadically. A construction that cannot get the lock waits up to its context instead of failing at once.
- Dependencies: none.
