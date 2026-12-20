# Tasks

## 1. Control channel

- [x] 1.1 Add `ErrNotRunning` and `ErrRunRejected`, a control request channel handled by the main loop, and the shared helper that sends a request and waits for the reply, the caller's context or the loop's exit; verify with tests that the methods return `ErrNotRunning` on an idle scheduler and `ErrTaskNotFound` for an unknown ID (scenarios "Scheduler not running" and "Unknown task")

## 2. Running now

- [x] 2.1 Implement `RunNow`: restore state when needed, set the window `[coveredUntil, now)` (empty when never scheduled), stop the pending timer, queue the run like a due one with expected time now, and mark the invocation manual; verify with `testing/synctest` tests for scenarios "Run now", "Window up to now", "Cron stays on its grid" and "Never run before"
- [x] 2.2 Verify that a manual run goes through the concurrency limit, retry policy, callbacks, statistics, run limit and suspension (scenarios "Goes through the concurrency limit" and "Counts like any run"), and that a failed manual run leaves its window open (scenario "Failed manual run")
- [x] 2.3 Reject a run when one is executing or queued, when the task is suspended and when now is after `NotAfter`, wrapping `ErrRunRejected`; verify with tests (scenarios "Run in progress" and "Suspended task")
- [x] 2.4 Add `Manual()` to `Invocation` and `InvocationInfo`; verify scenarios "Scheduled run" and "Manual run" for the task and its success and error callbacks

## 3. Persistence

- [x] 3.1 Add `InvocationRecord.Manual` and fill it in `record`; add migration 3 for every dialect adding a `manual` boolean column, not null, default false, to the invocation log, and include it in the insert statement; verify with tests on SQLite, PostgreSQL and SQL Server that a manual record round-trips and that old rows read as not manual (scenarios "Manual record stored" and "Old rows")

## 4. Pausing

- [x] 4.1 Implement `Pause`: stop the timer, drop a queued run like Stop does, mark the unit paused, add `StatusPaused` to `TaskStatus` and the status derivation (after running and queued, before suspended), and do not reschedule after an executing run finishes; verify with `testing/synctest` tests for scenarios "Paused task does not run", "Pause during a run", "Pause drops a queued run" and "Pause keeps saved state"
- [x] 4.2 Implement `Resume`: clear the flag and schedule from the covered-until point; verify scenarios "Resume within drift" and "Resume after a long pause", that resuming an unpaused task changes nothing, and that Stop and Start and a replacement clear the pause (scenarios "Pause does not survive a restart", "Paused snapshot", "Paused during a run" and "Paused counted in health")
- [x] 4.3 Verify that a paused task can still be run now and stays paused afterwards

## 5. Documentation and integration

- [x] 5.1 Document `RunNow`, `Pause` and `Resume`, including that an interval schedule's grid continues from a manual run's end, in doc comments and the guide in `docs/`; add an `Example`; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
