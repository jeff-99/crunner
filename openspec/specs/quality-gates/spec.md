# quality-gates Specification

## Purpose
Defines the checks every change to the repository must pass: continuous integration, the supported Go versions, container-backed tests that cannot be skipped silently in CI, and a test suite that can be run repeatedly.

## Requirements

### Requirement: Continuous integration on every change
The repository SHALL run a continuous integration workflow on every pull request and every push to the main branch. The workflow SHALL check formatting, build the module, run `go vet`, verify the module dependencies and that `go.mod` and `go.sum` are tidy, scan the dependencies for known vulnerabilities, and run the Docker-free tests with the race detector.

#### Scenario: Pull request is checked
- **WHEN** a pull request is opened or updated
- **THEN** the workflow runs formatting, build, vet, dependency, vulnerability and race-enabled test checks and reports its result on the pull request

#### Scenario: Unformatted code fails
- **WHEN** a pull request contains a Go file that `gofmt -l` lists
- **THEN** the workflow fails

### Requirement: Supported Go versions
The project SHALL support the Go version required by `go.mod` and the latest stable Go release, and the workflow SHALL run the tests on both.

#### Scenario: Both versions are tested
- **WHEN** the workflow runs
- **THEN** the test job runs once with the Go version from `go.mod` and once with the latest stable Go release

### Requirement: Container-backed tests are required in CI
The tests that need PostgreSQL and SQL Server containers SHALL run in a dedicated CI job, and when `CRUNNER_REQUIRE_DOCKER` is set, a container that cannot be started SHALL fail the test instead of skipping it. Without that variable, the tests SHALL skip when Docker is unavailable, so the rest of the suite can run without it.

#### Scenario: CI cannot silently skip
- **WHEN** `CRUNNER_REQUIRE_DOCKER` is set and a database container fails to start
- **THEN** the dependent tests fail

#### Scenario: Local run without Docker
- **WHEN** `CRUNNER_REQUIRE_DOCKER` is not set and Docker is not available
- **THEN** the container-backed tests are skipped and the rest of the suite runs

### Requirement: Repeatable test suite
The root package's tests SHALL pass when run repeatedly in one process (`-count` above 1) and SHALL NOT depend on process-wide state left by other tests, including the OpenTelemetry global providers.

#### Scenario: Repeated run
- **WHEN** the root package's Docker-free tests are run with `-count=3`
- **THEN** every repetition passes

#### Scenario: Global providers are isolated
- **WHEN** the test that installs the OpenTelemetry global providers runs
- **THEN** it runs in its own process and does not change the providers seen by any other test

### Requirement: Long simulations run on a schedule
The five-day simulation tests SHALL run in a scheduled workflow, and MAY be skipped in the pull request workflow.

#### Scenario: Nightly simulation
- **WHEN** the nightly schedule fires
- **THEN** the full root suite runs, including the simulations that pull requests skip
