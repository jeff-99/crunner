# Proposal

## Why

An independent review reproduced a race that runs the same trigger window twice at once. `RegisterTask` publishes a task, then checks whether the scheduler is running and sends a scheduling request; `Start` enumerates the published tasks and sends one request per task. When `Start` runs between those two steps in `RegisterTask`, the main loop receives two requests for the same unit, arms two timers, and both fire. The two runs received the identical window `[Start, End)`.

Two concurrent executions of one task's window break the library's central promise, contiguous non-overlapping windows, and can double a side effect. The race detector does not report it because there is no unsynchronised access, only a logical race.

The "Concurrency safety" requirement also still describes the periodic summary, which `remove-summary-logging` removed.

## What Changes

- The main loop ignores a scheduling request for a task it already owns in the current run of the scheduler, so a task is scheduled exactly once per `Start`, whichever of `Start` and `RegisterTask` sends the request first or both do.
- The "Concurrency safety" requirement is replaced by "Safe concurrent use", which gains a scenario for `Start` racing a registration, and whose stale scenario about summaries is replaced by one about readers of task snapshots.
- No API changes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `scheduler-lifecycle`: "Concurrency safety" is replaced by "Safe concurrent use", which adds the guarantee that a task is scheduled once however `Start` and registration interleave, and drops the scenario about periodic summaries.

## Impact

- Code: the schedule-request case of `mainLoop` in `scheduler.go`, plus tests in `scheduler_test.go` and an in-package test.
- Behaviour: a bug fix. No caller can depend on a task running twice per window.
- Dependencies: none. Independent of the other correctness changes.
