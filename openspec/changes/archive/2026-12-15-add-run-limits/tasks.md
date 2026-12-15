## 1. Options and validation

- [x] 1.1 Add `MaxRuns` and `OnCompleted` to `SchedulingOptions`, `WithMaxRuns(n)`, `WithCompletedCallback(f)`, the `CompletedCallback` type and `CompletionReason` (`CompletedMaxRuns`, `CompletedNotAfter`); validate MaxRuns > 0 and a non-nil completed callback in `validateRegistration`; verify with unit tests that invalid registrations return an error matching `ErrInvalidOption` and leave an existing same-ID task running

## 2. Limits and completion

- [x] 2.1 Add the completion helper: main-loop `CompareAndDelete` of the unit, stops its timer, never calls `StateStore.Delete` or the removed callback; verify with a store spy that `Delete` is not called and with a test that a replacement registered under the same ID survives
- [x] 2.2 Enforce NotAfter in `scheduleWindow` against the computed window end (inclusive), including merged windows and the first window after a restore; verify with synctest tests for an interval task stopping at NotAfter, the exact-boundary case, backfill bounded by NotAfter, and a merged window straddling NotAfter
- [x] 2.3 Enforce MaxRuns against the persisted count, after each recorded run and when the first window is scheduled after a restore; verify with synctest tests for exactly N runs, drift-skipped runs not counting, failed runs counting, a limit that holds across a restart, and a completed ID that completes again without a run
- [x] 2.4 Raising a limit on re-registration continues from saved state; verify with a synctest test using a shared store
- [x] 2.5 Call the completed callback asynchronously with a `TaskInfo` snapshot and the reason, wait for it in `Stop`; verify with tests for both reasons, a blocking callback not stalling other tasks, `Stop` waiting, the callback firing again after a restart, and the removed callback not being called

## 3. Docs

- [x] 3.1 Update the doc comments of `WithNotAfter`, `WithMaxRuns` and `WithCompletedCallback` (completion keeps history, the callback must be idempotent, the merged-window tail is dropped); add a "Run limits" section to `docs/windows-skips-and-backfill.md`, correct its note that `WithNotAfter` has no effect, and verify `go test -race ./...` passes
