# Proposal

## Why

Since `retain-failed-windows`, a task that keeps failing never gives up: a caught-up task's window grows with every failure, and a backfill retries the same window every 500 ms. A task that is clearly broken should stop, tell someone, and wait until it is deployed again.

## What Changes

- **BREAKING (behaviour)**: every task is suspended after 10 consecutive failed runs by default. The scheduler option `WithMaxConsecutiveFailures(n)` sets the limit for all tasks; `0` means never suspend, and a negative value is treated as 0. Errors, panics and cancelled runs count as failures. A successful run resets the count. Drift skips neither count nor reset it.
- A suspended task stays registered but is no longer scheduled: it has no pending timer and is not rescheduled by Stop and Start in the same process. Its windows, counts and last error are kept. `TaskInfo` gains `Suspended`.
- Add the scheduler option `WithSuspendCallback(f)`. The callback is called once per suspension, asynchronously, with the task ID, the trigger metadata of the run that failed last, and its error. Stop waits for it.
- Registering a task under the ID of a suspended task resumes it. Replacing a task is an ordinary fresh registration; with the state store (`add-state-store`) the new registration continues from the saved checkpoint, so its first window covers the span that failed. The failure count is not saved and starts at 0.
- Suspension is not persisted. A process restart that registers the task again resumes it.

## Capabilities

### New Capabilities
- `task-suspension`: counting consecutive failures, suspending a task, the suspend callback, how suspended tasks appear in snapshots, and resuming by registration.

### Modified Capabilities

## Impact

- Code: `scheduler.go` (scheduler option and callback, failure counter, suspension in `handleRunResult`, scheduling skipping suspended units, `TaskInfo`), and tests.
- API: additive: `WithMaxConsecutiveFailures`, `SuspendCallback`, `WithSuspendCallback` and `TaskInfo.Suspended`. **BREAKING** behaviour: tasks that fail 10 times in a row stop running. There is no per-task option and no way to restore the old behaviour other than `WithMaxConsecutiveFailures(0)`.
- Dependencies: none added. **Depends on `retain-failed-windows` and `add-state-store`** (archive them first, in that order): resuming by registration relies on the state store's checkpoint. It overlaps textually with `add-concurrency-limit` in `scheduler.go`.
