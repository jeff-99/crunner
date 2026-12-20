# Proposal

## Why

A host that runs crunner has no good way to ask whether it is working. The scheduler has no readiness or health signal, and a task can be silently out of service for two reasons that look the same in a snapshot, "no next run time": its schedule returned an error, or its saved state could not be loaded. A failing state store is also invisible by default, because the default logger discards output and a failed `Record` only logs. An independent review ranked this among the first things an adopter would look for, for a readiness probe and for alerting.

## What Changes

- `TaskInfo` gains `Problem error`: why the task is not scheduled when it should be, the schedule's error or the state load error, and nil while the task is healthy. It clears when the problem clears.
- A new `Scheduler.Health() Health` returns a snapshot: whether the scheduler is running, how many tasks are registered, parked (with a problem), suspended and paused, how many state store calls failed in total, and the last such error and when it happened. `Health.Ready()` reports running with no parked tasks.
- A new OpenTelemetry counter, `crunner.store.errors`, counts failed store calls by operation (`load`, `record`, `delete`).
- No existing behaviour changes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `task-inspection`: new requirements for the problem of a task and for the scheduler's health snapshot.
- `telemetry`: a new requirement for the store error counter.

## Impact

- Code: `TaskInfo` and `publish` in `scheduler.go`, a new `Health` type, counters updated where `Load`, `Record` and `Delete` fail, `telemetry.go`, and tests.
- API: additive (`TaskInfo.Problem`, `Health`, `Scheduler.Health`, `Health.Ready`). The `Paused` count of `Health` is zero until `add-run-now-and-pause` exists.
- Dependencies: none required. `retry-failed-state-load` makes a parked task recover; this change makes the parked state visible, and the two are independent.
