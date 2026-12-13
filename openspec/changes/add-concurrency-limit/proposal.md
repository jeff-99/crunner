# Proposal

## Why

When triggers fire, the scheduler starts every due run at once, so many timers firing together can overload the host. Callers need a way to cap how many runs execute in parallel. When the cap is reached, they also need a predictable order for the runs that are waiting, one that favours important tasks without letting less important ones be skipped for drift forever.

## What Changes

- Add a scheduler option `WithMaxConcurrentRuns(n)` that limits how many task runs execute at once across the whole scheduler. `0`, the default, means no limit, which keeps today's behaviour.
- Add a task option `WithPriority(p)` (an `int`, default `0`, higher runs first).
- Runs that are due while every slot is taken wait in a ready queue. Each time a slot frees up, the highest-ranked queued run starts. Runs are ranked by effective priority, then by the least time left before their `MaxDrift` runs out, then by the order they were queued.
- Drift is checked when a run is queued and again when it leaves the queue. Time spent waiting counts as drift, so a run that waited too long is skipped as usual.
- Fairness: each consecutive drift skip raises a task's effective priority by 1, up to +5, and the boost resets after the task runs. Backfill runs are never skipped, so they get no boost and can wait behind higher-priority tasks.
- Skip callbacks and other callbacks do not take a slot. Backfill runs do take a slot and wait in the queue like any other run.
- On Stop, queued runs are dropped without calling any callback. Their windows stay uncovered and are handled by the existing drift rules on the next Start. A task that is removed or replaced while it has a queued run never executes that run.
- `TaskInfo` gains `Priority` and `Queued`.

## Capabilities

### New Capabilities
- `run-admission`: the scheduler-wide limit on concurrent runs, the ready queue, how queued runs are ranked, and the fairness boost.

### Modified Capabilities
- `scheduler-lifecycle`: construction gains the concurrent-run limit option. Stopping drops queued runs.
- `task-registration`: tasks gain a priority option.
- `task-execution`: drift skipping also covers time spent waiting in the ready queue.
- `task-inspection`: task snapshots report priority and whether a run is queued.

## Impact

- Code: `scheduler.go` (options, the main loop now holds due runs in a ready queue instead of starting them as soon as they are due, `TaskInfo`), and new tests.
- API: additive only. New `WithMaxConcurrentRuns`, `WithPriority`, `SchedulingOptions.Priority`, and the `TaskInfo.Priority` and `TaskInfo.Queued` fields. No breaking changes. Without the new options, behaviour is unchanged.
- Dependencies: none added. No dependency on other changes. `add-cron-daemon` lists this change as a prerequisite for `max_concurrent_jobs`.
- Out of scope: run duration and resource statistics, resource-aware planning, limits for groups of tasks, and manual or run-now runs.
