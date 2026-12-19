# Tasks

## 0. Preconditions

- [x] 0.1 Rebase onto `main` after `replace-zerolog-with-slog` has merged; verify `go build ./...` passes

## 1. Remove summary logging

- [x] 1.1 Remove `WithSummaryInterval`, the `summaryInterval` field and its default, `emitTaskSummaries`, the `lastReported*` fields and the summary ticker case in `mainLoop`; drop `WithSummaryInterval` from `TestStressConcurrentRegisterReplaceRemoveStop`; verify `go build ./...` passes and `grep -n -i summar *.go` finds nothing
- [x] 1.2 Remove `telemetry.recordSummary` and update the `telemetry` doc comment that lists log records; in `TestLogRecordsForSignificantEvents`, drop `WithSummaryInterval` and replace the summary assertion with one that no "Task summary" record is emitted (scenario "No summary records"); verify the telemetry tests pass

## 2. Behaviour tests

- [x] 2.1 Add a `testing/synctest` test with a recording `slog` handler at info level and a task every 250 ms for one minute, asserting that no record at info or above is emitted (scenario "No periodic output")
- [x] 2.2 Verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
