# Proposal

## Why

A host that runs crunner has no good way to ask whether it is working, and a task snapshot cannot say what a task is doing.
- `TaskInfo` describes a task's state with three booleans, `Running`, `Queued` and `Suspended`, and a next-run time that is zero for several different reasons. A reader has to combine them to guess the state, and the combinations can be inconsistent. Planned work (`add-run-now-and-pause`) would add more flags.
- A registered task can be silently out of service for two reasons that look the same, "no next run time": its schedule returned an error, or its saved state could not be loaded.
- A failing state store is invisible by default: the default logger discards output, and a failed `Record` only logs.
- The scheduler has no readiness or health signal.

An independent review ranked this among the first things an adopter looks for, for a readiness probe and for alerting.

## What Changes

- **BREAKING** (API): `TaskInfo` gets a single `Status` of a new `TaskStatus` type, with the values `StatusIdle`, `StatusWaiting`, `StatusQueued`, `StatusRunning`, `StatusSuspended` and `StatusStalled`, and a `String()` method. `TaskInfo.Running`, `TaskInfo.Queued` and `TaskInfo.Suspended` are removed.
- `TaskInfo` gains `Problem error`: why a stalled task is not scheduled, the schedule's error or the state load error, nil otherwise.
- A new `Scheduler.Health() Health` returns a snapshot: whether the scheduler is running, the number of registered tasks, how many tasks are in each status, the total number of failed state store calls, and the last such error and when it happened. `Health.Ready()` reports running with no stalled task.
- A new OpenTelemetry counter, `crunner.store.errors`, counts failed store calls by operation (`load`, `record`, `delete`).

## Capabilities

### New Capabilities

### Modified Capabilities
- `task-inspection`: "Task snapshot contents" reports a status instead of the queued and in-progress flags; new requirements for the status, the problem of a task and the scheduler's health.
- `task-suspension`: "Suspended tasks in snapshots" reports the status suspended.
- `telemetry`: a new requirement for the store error counter.

## Impact

- Code: `TaskInfo` and `publish` in `scheduler.go`, a new `Health` type and `TaskStatus`, the gauge callback in `telemetry.go` (it reads the running and queued flags), counters updated where `Load`, `Record` and `Delete` fail, and every test that reads `Running`, `Queued` or `Suspended` (about 35 lines), plus `example_test.go`.
- **BREAKING** (API): the three booleans are removed. Migration: `info.Running` becomes `info.Status == StatusRunning`, `info.Queued` becomes `info.Status == StatusQueued`, and `info.Suspended` becomes `info.Status == StatusSuspended`.
- Dependencies: none required. `retry-failed-state-load` makes a stalled task recover; this change makes the state visible, and the two are independent. `add-run-now-and-pause` depends on this change and adds `StatusPaused`.
