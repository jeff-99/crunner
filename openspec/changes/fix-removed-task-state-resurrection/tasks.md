# Tasks

## 1. Exclusion

- [x] 1.1 Add a regression test first: a store whose `Record` blocks on a channel after it is entered, a task whose result is being written, and a `RemoveTask` on another goroutine; release the write after `RemoveTask` has started and assert that the store holds no state for the task once `RemoveTask` returns (scenario "Write racing a removal"); confirm it fails on `main`
- [x] 1.2 Add a mutex to the scheduling unit; in `record`, lock it, re-check `isRegistered(su)` and skip the write when the task is no longer registered; in `RemoveTask`, lock the removed unit's mutex around `stateStore.Delete`; verify 1.1 passes and the existing removal tests pass (scenarios "Removed task starts fresh", "Removal while idle" and "Delete failure")
- [x] 1.3 Add a `testing/synctest` test for a run that is executing when its task is removed and then finishes (scenario "Run finishing during removal"); verify the removed callback is still called once and the success callback behaviour is unchanged

## 2. Documentation and integration

- [x] 2.1 Replace the sentence on the `RemoveTask` doc comment that says a finishing run can write its state back with the guarantee; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
