# Design

## Context

Two paths ask the main loop to schedule a task for the first time:
- `RegisterTask` stores the new unit in `s.tasks`, then, if the scheduler is running, sends it on `newTaskCh`.
- `Start` sets the state to running, starts the main loop, then walks `s.tasks` and sends every unit on `newTaskCh`.

If `Start` publishes the running state and walks the map after `RegisterTask` stored the unit but before it checked the state, both send. The main loop's schedule-request case checks only that the unit is still the registered one for its ID, then calls `scheduleTask`, which arms a timer for the unit. A second request replaces the unit's timer reference without stopping the first, so two timers fire, and `processTask` guards against a queued duplicate but not a running one.

The main loop keeps `owned`, a map from task ID to the unit it currently schedules. It is recreated at the start of every run of the loop, so it is empty after a Stop and Start.

## Goals / Non-Goals

**Goals:**
- A task is scheduled exactly once per `Start`, for every interleaving of `Start`, `RegisterTask` and replacement.

**Non-Goals:**
- Changing how `RegisterTask` and `Start` publish state, or their locking.
- Guarding against two schedule requests caused by anything other than these two paths. Rescheduling after a run does not use `newTaskCh`.

## Decisions

- **Deduplicate in the main loop.** In the schedule-request case, if `owned[id] == receivedUnit` the request is a duplicate and is ignored (with a trace message). Only that one goroutine reads and writes `owned`, so this needs no new synchronisation, and it covers every interleaving because both senders end up at the same place. Because `owned` is rebuilt on each run of the loop, a Stop and Start cycle still schedules every registered task again, and a replacement is a different unit, so it is not ignored.
- **Leave the senders alone.** Making `Start` and `RegisterTask` exclude each other would need a lock held across the channel send, which can block while the loop is stopping. Considered and rejected: the deduplication is smaller and has no new lock ordering.

## Risks / Trade-offs

- [A unit that completes or is suspended stays in `owned` until the loop exits] → Such a unit is no longer registered or is not scheduled again anyway, and a re-registration is a new unit.
- [The pause-in-a-log-handler technique used to reproduce the race depends on where the "Task registered" record is emitted] → The regression test also sends a duplicate request directly in an in-package test, which does not depend on it.
