# Tasks

## 1. Options and inspection fields

- [x] 1.1 Add `WithMaxConcurrentRuns(n)` (clamp values below 0 to 0 in `New`) with a doc comment covering slot semantics; verify with a test in `options_internal_test.go` for the default 0 and the negative clamp
- [x] 1.2 Add `SchedulingOptions.Priority` and `WithPriority(p)` with a doc comment on the +5 boost cap; verify with tests that the default is 0, a negative priority is accepted, and a replacement registration takes the new priority
- [x] 1.3 Add `TaskInfo.Priority` and `TaskInfo.Queued` and fill them in `publish`; verify with a test that a registered task's snapshot reports its priority

## 2. Ready queue and dispatch

- [x] 2.1 Move the drift check and skip-and-merge path out of `processTask` into a helper, and increment `consecutiveSkips` in it; verify that all existing drift tests still pass
- [x] 2.2 Split `processTask` into `due` (drift check, then enqueue) and `dispatch` (slot check, ranking, second drift check, start the run and reset `consecutiveSkips`), with `running` counted on the main loop and decremented in the `doneCh` case; verify that the whole existing test suite passes unchanged with no limit
- [x] 2.3 Implement `ranksBefore(a, b)` with effective priority (skip boost, capped at 5), drift deadline and sequence number; verify with a table test in an internal test file covering each tie-break and the cap
- [x] 2.4 Make `NextRunTime` equal `ExpectedTriggerTime` and `Queued` true while a run is queued; verify with a synctest test for the "Queued run" inspection scenario
- [x] 2.5 Drop entries for removed or replaced units in `dispatch` without taking a slot; verify with a synctest test that a removed task's queued run never executes

## 3. Run admission behaviour tests (synctest)

- [x] 3.1 Test "Limit caps parallel runs", "No limit by default" and "First runs take the free slots" by checking the maximum number of runs executing at once and which runs start first
- [x] 3.2 Test "Higher priority first", "Closest to its drift limit first" and "Queued earlier first" by recording the start order
- [x] 3.3 Test the task-execution scenarios "Skipped after waiting for a slot" (skip at 28s, next window [10s, 30s)) and "Queued run within drift" (runs at 23s)
- [x] 3.4 Test "Starved task eventually runs", "Boost is capped" and "Boost resets after a run"
- [x] 3.5 Test "Backfill does not monopolise slots"
- [x] 3.6 Test "Skip callback does not take a slot" with a blocking skip callback

## 4. Stop with queued runs

- [x] 4.1 Clear `Queued` on owned units in the main loop's exit cleanup and discard the queue; verify with synctest tests for "Stop drops queued runs" (no callbacks, window covered after restart) and "After Stop with a queued run"
- [x] 4.2 Run `go test -race ./...` and verify that it passes, including a new race test that registers, removes and inspects tasks with a limit of 1

## Workflow follow-up

- Archive the change after review and sync the delta specs into `openspec/specs/`.
