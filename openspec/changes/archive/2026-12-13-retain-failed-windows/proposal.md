# Proposal

## Why

Today a failed run still counts its window as done: the next window starts where the failed one ended, so the failed time span is never processed again. This change makes a window count as done only when its run succeeds. It is also the basis for resuming after a restart (`add-state-store`): a run that failed, or that was cut off by a stop, is simply covered again.

## What Changes

- **BREAKING (behaviour)**: only a successful run advances the point up to which a task's timeline is covered. A run that returns an error, panics or is cancelled (by its timeout or by Stop) leaves its window open.
- **A caught-up task** merges a failed window into the next one the same way a drift skip does, without a skip callback: the next window starts at the failed window's start and ends at the first point of the schedule after now. Without further limits the window keeps growing while runs keep failing; `add-failure-suspension` caps this by suspending the task.
- **A backfilling task** retries a failed window with its original bounds, eligible 500 ms after the failed run returned, so a backfill processes historical windows one at a time and never merges them.
- Stopping and restarting the scheduler in the same process covers a window again if its run failed or was cut off by the stop.
- No API changes and no option to restore the old behaviour.

## Capabilities

### New Capabilities

### Modified Capabilities
- `task-execution`: "Trigger windows" now starts each window at the end of the previous *successful* window. New requirements define how a failed window is merged for a caught-up task and retried for a backfilling task.

## Impact

- Code: `scheduler.go` (`handleRunResult`, `scheduleWindow`, unit fields tracking coverage and the retry delay), plus tests that assert windows after an errored or panicking run.
- API: no signature changes. **BREAKING** behaviour: tasks now see a failed span again, merged into the next window or retried as-is while backfilling. A task that relied on failed windows being dropped must handle them itself.
- Dependencies: none added. No dependency on other changes. `add-failure-suspension` and `add-state-store` depend on this change. It overlaps textually with `add-concurrency-limit` in `scheduler.go` but modifies different requirements.
