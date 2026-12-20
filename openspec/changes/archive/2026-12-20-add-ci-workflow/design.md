# Design

## Context

The root package's tests are Docker-free and run in a couple of seconds, apart from two five-day `testing/synctest` simulations that are skipped with `-skip /5_days`. `sqlstore` runs against SQLite in-process and against PostgreSQL 16 and SQL Server 2022 through testcontainers, which take about 40 seconds to start. `go.mod` requires Go 1.26.1. The OpenTelemetry global providers delegate to the first provider installed in a process.

## Goals / Non-Goals

**Goals:**
- A pull request shows within minutes whether the library builds, vets, passes its race-enabled tests and has known vulnerabilities.
- The container-backed tests are known to have run, not merely to have been skipped.
- The suite can be run repeatedly.

**Non-Goals:**
- Linters beyond `gofmt` and `go vet`. `staticcheck` or `golangci-lint` can be added once the code base passes them.
- Release automation, tagging or publishing.
- Cross-platform builds. The library has no platform-specific code.

## Decisions

- **Three jobs.** `test` is a matrix over the Go versions, running everything that needs no Docker (`CRUNNER_TEST_NO_DOCKER=1`, `-race`, `-skip /5_days`); `integration` runs the container-backed tests with `CRUNNER_REQUIRE_DOCKER=1`; `simulation` runs on a nightly schedule and on manual dispatch with the full root suite, including the five-day simulations. `lint` runs `gofmt -l`, `go vet`, `go mod verify`, `go mod tidy -diff` and `govulncheck ./...`.
- **Go versions.** The minimum is read from `go.mod` with `go-version-file`, and the second matrix entry is `stable`. This states the support policy: the version in `go.mod` and the current stable release.
- **`CRUNNER_REQUIRE_DOCKER` turns a skip into a failure.** The fixture's `start` method currently calls `t.Skipf` when the container could not be started. With the variable set it calls `t.Fatalf`. Without it, behaviour is unchanged, so contributors without Docker can still run the suite.
- **Child process for the global-provider test.** The test re-executes the test binary with `-test.run` for itself and an environment marker, and asserts on the child's exit status and output. The parent never installs global providers, so the test can be repeated and does not depend on test order. Considered: resetting the OpenTelemetry global state, which the API does not expose, and skipping the test when it has already run, which would hide the problem under `-count`.
- **Few third-party actions.** Only the official `actions/checkout` and `actions/setup-go` are used; `govulncheck` is installed with `go install`, to keep the supply-chain surface small.

## Risks / Trade-offs

- [Container jobs are slow and need Docker on the runner] → They are a separate job, so the fast job reports first. GitHub-hosted Ubuntu runners include Docker.
- [`govulncheck` can fail a pull request because of a vulnerability in a dependency unrelated to the change] → That is the point of the check; the job can be re-run after updating the dependency, and the failure is visible and attributable.
- [`stable` moves, so a new Go release can break the build without a code change] → It shows an incompatibility early, which is the reason to test it.
