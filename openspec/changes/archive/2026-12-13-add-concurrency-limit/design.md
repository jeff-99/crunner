# Design

## Context

All per-task state belongs to `mainLoop` (`scheduler.go`). When a timer fires, it sends the unit on `tasksIn`. The main loop then calls `processTask`, which checks drift and either skips the run (calling the skip callback in its own goroutine) or starts the run in a new goroutine at once. When a run finishes, its goroutine sends a `runResult` on `doneCh`, and `handleRunResult` records it and arms the next timer. Nothing limits how many runs execute at once. See proposal.md for why that is a problem, and `specs/run-admission/spec.md` for the required behaviour.

## Goals / Non-Goals

**Goals:**
- Admission control (queueing, ranking, slot counting) lives entirely inside the main loop, so it needs no new locks.
- With no limit set (the default), a run that is due starts along exactly the same path as today.

**Non-Goals:**
- Expiring queued runs ahead of time while every slot is still taken (see Risks).
- Weighted fair sharing or limits per group of tasks.

## Decisions

### Split `processTask` into a due step and a dispatch step
`processTask` becomes:
1. **due(su)**: called when the timer fires. It checks drift. If the run is too late, it skips it exactly as today. If not, it adds the run to the ready queue and sets `su.queued = true`.
2. **dispatch()**: called after every enqueue and every `doneCh` result. While `running < limit` (or with no limit at all) and the queue is not empty, it takes the best-ranked entry and checks it again. An entry whose unit is no longer registered is dropped. An entry that is now past its drift limit is skipped through the existing skip path. Any other entry starts executing with `ActualTriggerTime = now`.

With no limit, `dispatch` starts the run in the same main-loop pass it was queued in, so timing doesn't change. Both the drift check and the skip-and-merge code are reused as they are. They move into a helper that `due` and `dispatch` both call.

*Alternative:* hold timers back until a slot frees up. Rejected, because ranking needs every candidate run to be visible at once.

### A slice with a linear scan instead of `container/heap`
A run's rank is computed from state that changes (skip counts), and the queue holds at most one entry per registered task, so an O(n) scan on each dispatch is cheap and simple. The comparison is a single `less(a, b, now)` function:
1. effective priority, descending: `priority + min(consecutiveSkips, 5)`.
2. drift deadline `ExpectedTriggerTime + MaxDrift`, ascending. For a backfill run `ExpectedTriggerTime` is the moment it was scheduled, so the same rule applies to it.
3. a sequence number assigned when the run is queued, ascending.

*Alternative:* a heap that is rebuilt on every dispatch. It is just as cheap for small queues and harder to read.

### No settle window: arrival order decides who gets a free slot
Timers fire on separate goroutines, so runs that are due at the same moment reach the main loop one at a time. `dispatch` runs after each one, so a run that finds a free slot starts at once, even if a higher-ranked run arrives a moment later. If 100 timers fire with 10 slots, the first 10 to arrive start and the other 90 are ranked. This was chosen deliberately: no delay is added to runs that find a free slot, and behaviour with no limit stays identical.

*Alternative:* wait a few milliseconds before dispatching so that simultaneous runs are all queued first. Rejected: it delays every run when a limit is set, and it only narrows the window rather than closing it.

### Count slots in the main loop
`running int` is a field owned by the main loop. It goes up when `dispatch` starts a run and down in the `doneCh` case. A slot is therefore freed only once the run's result has been processed, after its success or error callback has returned. Those callbacks run inside the run's goroutine today, so they count toward the run. Skip callbacks run outside any slot, as before.

### Consecutive skips are stored on the unit
`schedulingUnit.consecutiveSkips` goes up in the skip path and is set to 0 when `dispatch` starts a run. It is counted whether or not a limit is set, but it only affects ranking. A replacement registration creates a new unit, so the count starts again from 0.

### Stop and stale entries
The queue is a local variable of `mainLoop`. On exit, the existing deferred cleanup also clears `queued` on every owned unit and publishes it. The queue itself is simply discarded, so no callbacks are called and `coveredUntil` is left as it was. A unit that was removed or replaced while queued is dropped lazily when `dispatch` reaches it, the same way stale `tasksIn` values are handled today. Stale entries never take a slot.

### Options and inspection
- `WithMaxConcurrentRuns(n int) SchedulerOption`. Values below 0 are treated as 0 in `New`, the same way `queueSize` is clamped.
- `WithPriority(p int) SchedulingOption` sets `SchedulingOptions.Priority`. No validation is needed.
- `TaskInfo.Priority` and `TaskInfo.Queued` are filled in by `publish`. While a run is queued, `NextRunTime` is its `ExpectedTriggerTime`.

## Risks / Trade-offs

- [A queued run past its drift limit is only skipped when a slot frees up, so its skip callback and its next window are delayed while every slot is busy] → Its window stays covered (the merge goes up to the first point after the actual skip time), and the spec states that the skip happens when the run leaves the queue. A timer per queued entry can be added later if needed.
- [Success and error callbacks hold a slot while they run] → This matches the current rule that a run "ends" when its result is reported, and keeps slow callbacks from starting new runs. It is documented on `WithMaxConcurrentRuns`.
- [Priority can still starve a task whose base priority is more than 5 below a task that is always due] → The boost cap bounds fairness on purpose. It is documented on `WithPriority`.
- [Priority only decides among waiting runs, so a low-priority run can take a free slot just before a high-priority run arrives] → Accepted (see the decision above); the high-priority run is first in line as soon as a slot frees up.
- [The linear scan is O(n) per dispatch] → n is the number of queued runs, at most the number of tasks. This is fine at the scale of this library.

## Migration Plan

The change only adds API. Without the new options, behaviour is unchanged. No migration is needed.
