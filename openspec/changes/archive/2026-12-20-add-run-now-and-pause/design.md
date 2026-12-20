# Design

## Context

All scheduling state of a task is owned by the main loop: its timer, its window, its queue membership and its running flag. Methods that change a task from outside, such as `RemoveTask`, work through the registry and let the loop notice. A manual run and a pause both need the loop to act, and need an answer to the caller, so they cannot be done by flipping a flag.

Windows are contiguous: each starts where the last successful window ended (`coveredUntil`), and its end is a point of the schedule's sequence, except a restored covered-until point.

## Goals / Non-Goals

**Goals:**
- Running and pausing an existing task, with its history, tags, callbacks and saved state intact.
- Everything a manual run does goes through the same paths as a scheduled one.

**Non-Goals:**
- Running with a caller-chosen window. A manual run always covers up to now.
- Pausing across restarts. A pause is a runtime control; persisting it would need a new field in the state store.
- Pausing or running tasks while the scheduler is not running.

## Decisions

- **Control requests go to the main loop through a channel.** `RunNow`, `Pause` and `Resume` send a request with a reply channel and wait for the answer, the caller's context, or the loop's exit. All three take a context, because the loop can be busy and an unbounded wait would hang the caller. A request carries the context of the run of the scheduler its caller saw, and a request that reaches a later run, after a stop and start, is answered with `ErrNotRunning` and not carried out. When the scheduler is not running they return `ErrNotRunning` without sending. This keeps all unit mutations on one goroutine and needs no new locks.
- **A manual run covers `[covered-until, now)` and moves covered-until to now on success.** This keeps windows contiguous and means a manual run does the work a scheduled run would have done up to this moment: a task whose due run is an hour away is caught up now, and its next scheduled window starts at the manual run's end. For a cron schedule the next point is still on the cron's grid. For an interval schedule, whose points are the previous window end plus the interval, the grid shifts to continue from the manual run's end. This is the one case where a window end is not a point of the schedule's sequence, and it is stated in the specification. When covered-until is not set yet, the window is empty and starts and ends at now.
- **Failure leaves the window open.** A failed manual run merges its window forward like any failed run, so the next scheduled run covers it too. For an interval schedule that window ends one interval after the manual run's end, because the points are counted from the failed window's end.
- **Admission.** The run is queued like a due run with an expected time of now, so the concurrency limit and priority apply and drift is zero at the start. `RunNow` returns once the run is queued or started, not when it finishes; results arrive through callbacks, snapshots and the store.
- **Rejections wrap `ErrRunRejected`.** A run is already executing or queued, the task is suspended (it needs a new registration), or now is after the task's `NotAfter`. An unknown ID returns `ErrTaskNotFound` and a stopped scheduler `ErrNotRunning`. A paused task can be run; it stays paused afterwards.
- **Pausing.** The loop stops the task's timer, drops a run waiting in the ready queue exactly as Stop does (not executed, no callbacks, window stays open), marks the unit paused and publishes it with the status `StatusPaused`, which ranks after running and queued and before suspended, so a task paused during a run shows running until the run ends. An executing run finishes and is recorded, and the task is not rescheduled afterwards. Pause is idempotent.
- **Resuming.** The loop clears the flag and schedules the task from its covered-until point, which is the same computation as after downtime: the missed windows merge into one, a run within MaxDrift starts at once, and a longer pause leads to one skip and one merged window with the usual skip callback.
- **Pause is not persisted and does not survive Stop.** Stop and Start schedule every registered task again, and a replacement is a new unit. Both clear the pause, and the documentation says so.
- **`Manual` is stored.** `InvocationRecord.Manual` and a migration add a `manual` column, boolean, not null, default false, to the invocation log. Without it, a manual run could not be told apart from a scheduled one when debugging.

## Risks / Trade-offs

- [A manual run shifts an interval schedule's grid] → Stated in the specification and documentation. A host that wants the grid unchanged should use a cron schedule.
- [A long pause produces a skip callback on resume] → That matches how the scheduler reports any late window, and a host can ignore it by checking the skip callback's window.
- [Adding a column needs a migration on every dialect] → One small `ALTER TABLE ... ADD COLUMN` per dialect, applied by the existing migration runner.
