# Contributing to crunner

Thank you for taking the time. crunner is small and its behaviour is specified in detail, so the best
contributions are the ones that keep it that way. By taking part you agree to the
[Code of Conduct](CODE_OF_CONDUCT.md). Contributions are licensed under the [MIT licence](LICENSE).

## Reporting bugs and asking for features

Open an issue. For a bug, include the crunner version, the Go version, a minimal program that shows it, and
what you expected. For a feature, say what you are trying to do before how you would like it to work: many
requests turn out to be possible already. For a vulnerability, follow [SECURITY.md](SECURITY.md) instead.

## How changes are made

Behaviour changes and public API changes go through OpenSpec, in `openspec/`:

- `openspec/specs/` holds the current requirements, with scenarios, for each area of the library.
- A change is a small, self-contained folder under `openspec/changes/` with a `proposal.md` (why and what),
  a `design.md` (how, and what was rejected), spec deltas and a `tasks.md`. Finished changes move to
  `openspec/changes/archive/`.
- Breaking changes are allowed before v1.0.0, but a change must say so explicitly and replaces the old
  behaviour outright: no deprecated aliases, shims or opt-out flags.

For a small bug fix or a documentation change, a pull request is enough. If you are not sure whether
something needs a change proposal, open an issue and ask.

## Tests

Every behaviour change needs a test, and a bug fix needs a test that fails without the fix. Tests that depend
on time use `testing/synctest`, so they run on a fake clock and take no real time; see
[docs/testing.md](docs/testing.md).

```sh
go vet ./...
go test -race -skip /5_days ./...          # the usual run
go test -race ./...                        # also the five-day simulations (a couple of minutes)
(cd internal/dbtest && go test -race ./...) # the SQL store against real databases
```

`internal/dbtest` and `examples/sample` are separate modules, so that database drivers and testcontainers do
not end up in the `go.mod` that users inherit. `./...` in the root does not include them.

The tests of the SQL store run against SQLite, PostgreSQL and SQL Server. The last two use containers
through testcontainers, so they need Docker:

| Variable | Effect |
|---|---|
| `CRUNNER_TEST_NO_DOCKER=1` | skip the container-backed tests, as does `go test -short` |
| `CRUNNER_REQUIRE_DOCKER=1` | fail instead of skipping when a container cannot start; CI sets it |

Without either variable the tests run when Docker is available and are skipped when it is not.

## Before you open a pull request

- `gofmt -l .` prints nothing, `go vet ./...` and `go test -race ./...` pass.
- Exported identifiers have a doc comment.
- The library's runtime dependencies are `robfig/cron` (the cron parser) and the OpenTelemetry API; avoid adding more.
- Describe what changed and why, and link the issue or the change proposal.

The continuous integration workflow (`.github/workflows/ci.yml`) runs the same checks, plus `govulncheck`, on
the Go version in `go.mod` and on the latest release.
