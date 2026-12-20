# Proposal

## Why

An independent review ranked two things first among what an adopter looks for and cannot find: running an existing task on demand, and pausing and resuming one without losing its progress. Today the only controls are registration, replacement and removal. `RemoveTask` deletes the task's saved state, so it cannot be used to pause, and the nearest thing to run-now, registering `At(time.Now())`, creates a different task rather than running the existing one with its tags, callbacks and history.

Hosts need these for operations: re-running a job after fixing its input, and holding a task during an incident without touching the others or discarding where it had got to.

## What Changes

- Add `Scheduler.RunNow(ctx, id) error`: start an invocation of a registered task now, outside its schedule. The invocation is a normal run: it goes through the ready queue and the concurrency limit, uses the task's retry policy, callbacks, telemetry and state store, and counts toward its statistics, run limit and suspension. Its window is `[covered-until, now)`, and when it succeeds the task's covered-until point moves to now, so the next scheduled window starts there.
- Add `Scheduler.Pause(ctx, id) error` and `Scheduler.Resume(ctx, id) error`; like `RunNow`, they take a context that bounds the wait for the scheduler's main loop. A paused task starts no runs and has no pending timer; its queued run is dropped and its executing run finishes normally. Resuming schedules it as after downtime: the windows that passed are merged into one run, which the drift rules may skip once and merge.
- Add `Invocation.Manual()` and `InvocationInfo.Manual()`, `InvocationRecord.Manual`, and the task status `StatusPaused`. The SQL store records the manual flag in a new column added by a migration.
- Add `ErrNotRunning` and `ErrRunRejected`.
- **BREAKING** (API): `InvocationInfo` and `InvocationRecord` gain a member, and `StateStore` implementations receive the new field. A custom `InvocationInfo` implementation, which no code in this repository has, would need the new method.
- The exception to "window ends are points of the schedule's sequence" for a manual run's end (see design).

## Capabilities

### New Capabilities
- `task-control`: running a task on demand, and pausing and resuming it.

### Modified Capabilities
- `task-metadata`: invocations report whether they are manual.
- `sql-state-store`: the invocation log stores the manual flag.

## Impact

- Code: new control requests handled by the main loop in `scheduler.go`, `Invocation` in `invocation.go`, `InvocationRecord` in `store.go`, a migration and the insert statement in `sqlstore`, `TaskInfo`, and tests.
- **BREAKING** (API): the additive members above. Existing stored rows read as not manual.
- Dependencies: depends on `add-scheduler-health`, which introduces `TaskStatus`; this change adds `StatusPaused` to it, and `Health` counts paused tasks automatically because it counts per status.
