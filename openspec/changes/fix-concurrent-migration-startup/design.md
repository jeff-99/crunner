# Design

## Context

`Store.migrate` runs `CREATE TABLE IF NOT EXISTS` for the migrations table, then reads the applied versions, then applies each missing migration in its own transaction. Two places assume "if it failed, someone else did it": after a failed create it reads the table, and after a failed `apply` it reads the applied versions and continues when the version is there. Both treat a failed read as a real error, but during the race the table or the version row may simply not be visible yet.

SQLite in WAL mode returns `SQLITE_BUSY` without consulting `busy_timeout` when a transaction that has read would have to upgrade to a write while another writer committed (a stale snapshot), and `SQLITE_BUSY` or `SQLITE_LOCKED` otherwise while a schema change is in progress. PostgreSQL reports concurrent `CREATE TABLE IF NOT EXISTS` as `duplicate_table` or a unique violation on its catalog, and SQL Server as a deadlock or an already-exists error.

## Goals / Non-Goals

**Goals:**
- Concurrent construction on one database succeeds on every supported dialect.
- A construction that can never succeed, for example without DDL rights, still fails at once.

**Non-Goals:**
- Changing the migrations themselves or the schema.
- Serialising construction across processes with an advisory lock.

## Decisions

- **Retry on classified contention, bounded by the context.** Each dialect gets an `isContention(error) bool` that recognises the errors above: SQLite `SQLITE_BUSY`, `SQLITE_LOCKED` and "database is locked"; PostgreSQL SQLSTATE `40P01`, `55P03`, `42P07` and `23505`; SQL Server error numbers 1205, 1222 and 2714. `migrate` wraps the create step and each apply in a helper that, on a contention error, first re-reads the state (table exists, version applied) and continues if the work is done, and otherwise sleeps 10 ms doubling up to 250 ms and tries again until the context ends. Errors that do not classify as contention are returned immediately, so the no-DDL-rights case is unchanged.
- **Classify, do not retry everything.** Retrying every failure until the context ends would turn a permanent error into a long hang for a caller that passes `context.Background()`. The classification is deliberately small and covered by tests, and an unknown contention error shows up as a failed construction the caller can report.
- **Reuse the existing "somebody else did it" checks.** They stay, now reached after each retry, so the first successful read ends the loop.

## Risks / Trade-offs

- [A contention error that is not classified still fails construction] → The classification covers the codes the three dialects document for these statements, and the concurrency test runs against all three.
- [A caller with a context without a deadline can wait indefinitely behind a lock held by a stuck process] → The wait is the caller's to bound, as for every other store call.
