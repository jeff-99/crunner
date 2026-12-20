# Documentation to-do before the first public release

Items from the independent open-source readiness review that are documentation or repository files, not library changes. Behaviour and API work is tracked as OpenSpec changes in `openspec/changes/`. Tick a box when its file is merged.

## Owner decisions first

- [ ] Confirm the right to publish and relicense the code extracted from `datahub-engine`, and name the copyright holder
- [ ] Choose the licence
- [ ] Decide whether `.agents/` stays in the repository (seven tracked files; they declare their own MIT terms)
- [ ] Decide whether `openspec/` stays public, and label `add-cron-daemon` as a proposal if it does
- [ ] Review the git history for private references and author email addresses before making the repository more visible
- [ ] Decide the supported Go versions (today: the version in `go.mod` and the latest stable release, set by `add-ci-workflow`)

## Front door

- [ ] `README.md`: what it is, install, a complete error-checked `RegisterTask`, `Start`, `Stop` example, links to the guides below
- [ ] README comparison: use crunner when work is defined by contiguous `[start, end)` windows and you need catch-up and drift handling; use robfig/cron or gocron for plain timed callbacks and a queue such as Asynq for distributed delivery
- [ ] README scope statement: pre-1.0, single process, one writer per task ID, no distributed coordination
- [ ] Package comment (`doc.go`) so pkg.go.dev has an overview
- [ ] Go Reference and CI badges, GitHub description and topics

## Repository files

- [ ] `LICENSE` (and `NOTICE` if the chosen licence or a dependency needs one)
- [ ] `CHANGELOG.md`
- [ ] `CONTRIBUTING.md`: tests, the OpenSpec workflow, Docker-backed tests and the `CRUNNER_TEST_NO_DOCKER` and `CRUNNER_REQUIRE_DOCKER` variables
- [ ] `SECURITY.md`
- [ ] `CODE_OF_CONDUCT.md`
- [ ] Issue and pull request templates
- [ ] `.gitignore` entries for generated sample databases and their sidecar files
- [ ] Replace the `datahub-engine` mention in `openspec/config.yaml`
- [ ] Tag plan: the first verified `v0.x` after the correctness fixes and CI are merged

## Guides

- [ ] Migration guide for the recent breaking changes, as a table: `*Scheduler` instead of an interface, `Every`/`Cron`/`At`, slog instead of zerolog, removal of `WithSummaryInterval`, renamed statistics and record fields, `OutcomeSucceeded`/`OutcomeFailed`/`OutcomeSkipped`, new log levels (start from the table in the archived `tidy-public-api` proposal)
- [ ] Operator guide: behaviour on restart, what happens when the state store is down, which errors to watch, idempotent side effects for overlapping ranges, single writer per task ID, tuning and limits
- [ ] SQL store guide: the schema and migrations, retention, `WithoutInvocationLog`, privileges needed to migrate, link from the package documentation
- [ ] Benchmark with many tasks due at once, and publish the numbers in the operator guide
- [ ] Observability guide: an end-to-end OpenTelemetry and Prometheus example, task-ID cardinality advice, log levels and volume
- [ ] Testing recipe for hosts: how to test with `testing/synctest` instead of a fake clock
- [ ] Update `add-cron-daemon` to the current API names before anyone implements it

## Documentation that ships with planned changes

These are tasks inside the OpenSpec changes, listed here so they are not forgotten.

- [ ] `StateStore`, `Schedule` and defaults contracts (`document-store-and-schedule-contracts`)
- [ ] `RunNow`, `Pause`, `Resume` and the interval-grid note (`add-run-now-and-pause`)
- [ ] `Drain` versus `Stop` (`add-drain-stop`)
- [ ] `Health`, `TaskInfo.Problem` and a readiness-probe example (`add-scheduler-health`)
- [ ] `OutcomeAbandoned` (`persist-abandoned-retries`)
