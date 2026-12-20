# Design

## Context

`Stop` calls `beginStop`, which under `lifecycleMu` moves the state from running to stopping, cancels the scheduler context, stops the telemetry observer and then does `<-s.loopDone`, an unconditional wait for the main loop to exit. Only then does it create the `drained` channel and a goroutine that waits for running tasks (`wg.Wait`), marks the scheduler idle and closes `drained`. `Stop` returns the channel and selects on it and on the caller's context.

The main loop checks the scheduler context only between events. While it runs `Schedule.Next` (during `scheduleWindow`) or a state store call, it cannot exit.

## Goals / Non-Goals

**Goals:**
- `Stop` returns within its context for every cause of delay, not only running tasks.
- A pending `Stop` does not block `Start` or other `Stop` calls.

**Non-Goals:**
- Interrupting user code that ignores cancellation. A `Schedule.Next` or store call that never returns keeps the scheduler from becoming idle, as a task that ignores cancellation already does.
- Changing what a stop does to queued runs, timers or callbacks.

## Decisions

- **Move the wait for the loop into the drain goroutine.** `beginStop` still moves to the stopping state, cancels the context and stops the observer under the lock, then creates `drained` and starts the goroutine, but the goroutine waits for `loopDone` first and then `wg.Wait`. The comment's invariant is kept: the loop owns all timer and wait-group additions, so once it is done nothing adds to the group, and only then is it safe to wait on it. The lock is released before anything blocks.
- **Keep the state machine.** The scheduler stays in the stopping state until the goroutine marks it idle, so `Start` returns its existing error and concurrent `Stop` calls get the same `drained` channel, as they do now for running tasks.
- **Document the contract on `Schedule`.** `Next` receives a context that is cancelled when the scheduler stops or the schedule timeout elapses; implementations must watch it. The change cannot enforce this.

- **A timed-out `Stop` does not abandon anything.** It has already cancelled the scheduler context, so nothing new starts, and the drain goroutine keeps waiting in the background. A later `Stop` joins the same drain through the existing `drained` channel. Work that ignores cancellation cannot be killed and keeps the scheduler stopping until it returns.

## Risks / Trade-offs

- [A stuck `Schedule.Next` leaves the scheduler stopping forever, so it can never be started again] → The same already holds for a task that ignores its context, and `Stop` now at least returns on time with an error saying so. The documentation names the requirement.
- [`stopObserving` runs under the lock before the loop has exited, as today] → Unchanged.
