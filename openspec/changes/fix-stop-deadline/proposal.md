# Proposal

## Why

`Stop(ctx)` is documented to return an error wrapping `ctx.Err()` when the caller's context ends before the scheduler has drained. An independent review reproduced that it does not hold when the scheduler's main loop is busy: a custom `Schedule.Next` that blocked for 3 seconds kept `Stop` waiting for 2.85 seconds with a 300 ms context, and it returned the error only after that.

The cause is that `Stop` first calls `beginStop`, which waits for the main loop to exit while holding the lifecycle lock, and only afterwards selects on the caller's context. The main loop is the one place that runs user code on the scheduler's own goroutine (`Schedule.Next`, state store calls), so a slow or stuck one makes `Stop` unbounded, and blocks `Start` and further `Stop` calls on the lock too.

A shutdown that cannot be bounded is a problem for every host that stops the scheduler on a signal with a deadline.

## What Changes

- `Stop` waits for the main loop and for running tasks within the caller's context. When the context ends first, it returns an error wrapping the context's error, as it already does for running tasks.
- `Start`, and further `Stop` calls, no longer block on the lifecycle lock while a stop is draining: they see the stopping state and return as they do today for tasks that are still running.
- The documentation of `Schedule.Next` states that implementations must return promptly when their context is cancelled.
- No API changes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `scheduler-lifecycle`: the "Stopping the scheduler" requirement extends the bound to the whole shutdown, including the scheduler's own loop.

## Impact

- Code: `Stop` and `beginStop` in `scheduler.go`, the doc comment of `Schedule` in `schedule.go`, tests in `stop_test.go`.
- Behaviour: `Stop` returns sooner in the failure case it was already meant to handle. A scheduler whose loop is stuck in user code does not become idle until that code returns, which matches how a running task already behaves.
- Dependencies: none. Independent of the other correctness changes.
