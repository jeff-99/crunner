# Tasks

## 1. Outcome

- [x] 1.1 Add `OutcomeAbandoned` (documented) and its `String()` case "abandoned" in `store.go`, and the `abandoned` text in `sqlstore`'s `outcomeText`; verify with tests that `String()` returns "abandoned" and that an abandoned record round-trips through the SQLite store with outcome text `abandoned`, a null start and finish time and its attempt number (scenario "Abandoned record")

## 2. Persisting the final outcome

- [x] 2.1 In `abandonRetry`, call `record` after `applyOutcome` with an `OutcomeAbandoned` record carrying the failure's error text and no start or finish time, before `advanceAfterFailure`; update the comment that says nothing is recorded; verify with a `testing/synctest` test (one concurrent slot, a hog task holding it, a retry policy, MemoryStateStore or a recording store) that the store receives state with the incremented counts and an abandoned record for attempt 2 (scenario "Dropped retry recorded")
- [x] 2.2 Add a test with `WithMaxRuns(1)`: the retry is dropped, the task completes, and the store holds a count of 1; then a second scheduler on the same store registers the task again and it completes without running (scenario "Dropped retry reaching a run limit"); confirm the test fails before 2.1 with a stored count of 0

## 3. Documentation and integration

- [x] 3.1 Document `OutcomeAbandoned` and the new record on `InvocationRecord` and `StateStore`, and add it to the retry documentation in `docs/`; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
