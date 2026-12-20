# Proposal

## Why

The repository has no continuous integration: nothing builds it, vets it, runs its tests or checks its dependencies when a change is proposed, and nothing says which Go versions are supported. An independent readiness review also found that:
- `TestGlobalProvidersAreTheDefault` passes once per process and fails when the root package is run with `-count=2`, because the OpenTelemetry globals delegate to the first provider ever set. A suite that cannot be repeated hides real flakiness behind a known one.
- The PostgreSQL and SQL Server tests silently skip when their containers cannot start (`sqlstore/fixtures_test.go`), so a CI job that is meant to run them would report success without running them.
- The five-day simulation subtests make the unfiltered root suite too slow for every pull request.

Without these gates a first public release has no way to show that it works, or to keep working.

## What Changes

- Add a GitHub Actions workflow that runs on every pull request and every push to `main`: format check, build, vet, `go mod verify` and a tidy check, race-enabled tests for the root package and the SQLite store on the minimum Go version in `go.mod` and on the latest stable release, and `govulncheck`.
- Add a separate job that runs the PostgreSQL and SQL Server tests in containers and fails when a container cannot start, using a new environment variable, `CRUNNER_REQUIRE_DOCKER`. Locally, the tests still skip when Docker is unavailable.
- Add a scheduled job that runs the five-day simulations that pull requests skip.
- Make `TestGlobalProvidersAreTheDefault` repeatable by running its body in a child process, so it never shares global state with other tests.
- Record in the specs what the project's quality gates are.

## Capabilities

### New Capabilities
- `quality-gates`: what continuous integration checks, which Go versions are supported, how container-backed tests are required in CI and optional locally, and that the test suite is repeatable.

### Modified Capabilities

## Impact

- Code: new `.github/workflows/ci.yml`, a change to `sqlstore/fixtures_test.go`, and a change to `telemetry_test.go`. No library code changes.
- Process: pull requests are expected to pass the workflow. Requiring it in branch protection is a repository setting the owner makes after the first run.
- Dependencies: `govulncheck` is installed in CI only, not added to `go.mod`.
- Depends on `fix-concurrent-migration-startup`, so that the SQLite job does not fail on `TestConcurrentStartup`.
