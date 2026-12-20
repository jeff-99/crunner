# Tasks

## 1. Test reliability

- [x] 1.1 Make `TestGlobalProvidersAreTheDefault` run its body in a child process (re-executing the test binary with an environment marker) and assert on the child's exit status and output; verify `go test -count=3 -skip /5_days .` passes (scenarios "Repeated run" and "Global providers are isolated")
- [x] 1.2 Add `CRUNNER_REQUIRE_DOCKER` to `sqlstore/fixtures_test.go` so a container start failure calls `t.Fatalf` when it is set and `t.Skipf` otherwise; verify both behaviours with a test that injects a failing starter (scenarios "CI cannot silently skip" and "Local run without Docker")
- [x] 1.3 Document `CRUNNER_TEST_NO_DOCKER` and `CRUNNER_REQUIRE_DOCKER` in a comment at the top of `sqlstore/fixtures_test.go`

## 2. Workflow

- [x] 2.1 Add `.github/workflows/ci.yml` with the `lint` job (`gofmt -l` must be empty, `go vet`, `go mod verify`, `go mod tidy -diff`, `govulncheck ./...`) and the `test` matrix (`go-version-file` and `stable`, `CRUNNER_TEST_NO_DOCKER=1`, `go test -race -skip /5_days ./...`); verify the workflow with `actionlint` or by running it on a branch (scenarios "Pull request is checked", "Unformatted code fails" and "Both versions are tested")
- [x] 2.2 Add the `integration` job (`CRUNNER_REQUIRE_DOCKER=1`, `go test -race ./sqlstore`) and the `simulation` job (nightly `schedule` plus `workflow_dispatch`, full root suite); verify the integration job fails when Docker is stopped on a test branch and the simulation job passes (scenario "Nightly simulation")
- [ ] 2.3 Run the workflow on the branch, fix any finding that is not caused by an unreleased dependency of other planned changes, and list in the pull request description the repository settings to apply afterwards (required status checks on `main`)
