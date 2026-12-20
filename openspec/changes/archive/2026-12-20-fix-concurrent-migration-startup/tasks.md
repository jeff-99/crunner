# Tasks

## 1. Contention handling

- [x] 1.1 Add a failing regression first: run `TestConcurrentStartup` for SQLite 100 times with a fresh database each time (scenario "Concurrent startup is reliable") and confirm it fails on `main`
- [x] 1.2 Add `isContention(error) bool` to each dialect with the SQLite, PostgreSQL and SQL Server codes listed in design.md, and unit-test it with representative error values for each dialect, including a non-contention error such as "permission denied"
- [x] 1.3 Wrap the migrations-table creation and each migration in a retry helper that re-reads the state after a contention error, continues when the work is done, and otherwise backs off from 10 ms to 250 ms until the context ends; verify that 1.1 now passes and the Docker-backed dialects pass `TestConcurrentStartup`
- [x] 1.4 Verify "No DDL rights" still returns an error at once (measure that it does not wait), and add a test for "Contention outlasting the context" with a SQLite connection that holds a write lock, asserting the error wraps `context.DeadlineExceeded` and names the step

## 2. Integration

- [x] 2.1 Verify `go vet ./...` and `go test -race ./...` pass, including the container-backed tests
