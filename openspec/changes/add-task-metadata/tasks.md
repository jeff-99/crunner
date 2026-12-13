# Tasks

## 1. Invocation types

- [ ] 1.1 Add `invocation.go` with `Window`, `Stats`, `InvocationInfo` and `Invocation` (read methods, `Annotate`, unexported `seal`); verify with unit tests: `Tags()` returns a copy, a later annotation replaces an earlier one, annotations after `seal` are dropped, and concurrent `Annotate` calls pass under `-race`
- [ ] 1.2 Add `WithTags` (copying the map) and `TaskInfo.Tags`; replace `TaskInfo.WindowStart`/`WindowEnd` with `TaskInfo.Window`; verify with tests for "Tags visible to the task and in snapshots" and "Caller's map is copied"

## 2. Tasks and callbacks

- [ ] 2.1 Change `Task` to `func(ctx, *Invocation) error` and `SimpleTask` accordingly; build the invocation in `startRun` from the unit's state and remove `TriggerMetadata`; verify with synctest tests for "Task receives its window and identity", "Statistics before this invocation" and "Tags cannot be changed through the invocation"
- [ ] 2.2 Seal the invocation in the run goroutine right after the task returns or panics, before the callbacks, and pass the annotations through `runResult`; log dropped annotations at debug level; verify with tests for "Annotation from a lingering goroutine", "Callback cannot annotate" and "Concurrent annotations"
- [ ] 2.3 Change `SuccessCallback`, `ErrorCallback`, `SkipCallback` and `SuspendCallback` to receive `InvocationInfo` (skip and suspend with a sealed invocation; suspend without the separate task ID); verify with synctest tests for "Error callback sees the window", "Skip callback sees the skipped window" and "Suspend callback identifies the task"
- [ ] 2.4 Update every existing test, example and doc comment that used `TriggerMetadata` or the old callback signatures, and verify that `go vet ./...` and `go test -race ./...` pass

## 3. State store

- [ ] 3.1 Rename `RunRecord` to `InvocationRecord` (with `Tags`, `Annotations` and `Window`) and `RunOutcome` to `Outcome`, add `TaskState.Tags`, and fill them in `handleRunResult` and the skip path; verify with recording-store tests for "Annotation recorded", "Annotations kept on failure", "Annotations kept on panic", "Next invocation starts empty", "Error record", "Skip record has no annotations" and "State after a failure"

## Workflow follow-up

- Archive after `add-state-store` and `add-failure-suspension`.
- If `add-opentelemetry` lands later, rebase it onto the `Invocation` API (tags and annotations as attributes).
