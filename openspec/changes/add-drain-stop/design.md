# Design

## Context

`Stop` moves the scheduler to the stopping state, cancels the scheduler context and waits for the main loop and the running tasks to return. Cancelling the context ends the main loop, and a task that finishes after that is not reported: the task goroutine sees the scheduler context done and does not send its result on, so the run's window stays uncovered. After `fix-stop-deadline` the wait for the loop is inside the drain goroutine and bounded by the caller's context.

A draining stop needs the main loop to keep running while tasks finish, so that their results are handled like any other and recorded, but without scheduling anything new.

## Goals / Non-Goals

**Goals:**
- Running tasks finish undisturbed and their results reach the store and the callbacks.
- Nothing new starts and nothing is rescheduled.

**Non-Goals:**
- Waiting for work that has not started. Queued runs and pending timers are dropped, as in `Stop`.
- A drain that waits forever. The caller's context bounds it.

## Decisions

- **A new method, not an option to `Stop`.** `Drain` and `Stop` have different effects on running work, and a distinct name says which one the caller gets. Considered: `Stop(ctx, WithDrain())`. A boolean-like option makes call sites ambiguous.
- **A draining flag, with the scheduler still stopping.** `Drain` moves the state from running to stopping, which already makes `scheduleWindow` return without arming timers, `Start` return its error and `RegisterTask` store the task without scheduling it. It then sends a drain request on a channel instead of cancelling the context. The main loop stops every timer, drops the ready queue and the pending retries as `Stop` does, and carries on handling run results.
- **Results are handled normally.** `handleRunResult` records the state, runs the callbacks, applies run limits and completes tasks. Rescheduling is a no-op because the state is no longer running. When the number of running runs reaches zero and the drain flag is set, the loop cancels the scheduler context, which ends it and lets the existing drain goroutine mark the scheduler idle.
- **Escalation.** If the caller's context ends first, `Drain` cancels the scheduler context, which is exactly what `Stop` does, and returns an error wrapping the context's error. A `Stop` call during a drain does the same, immediately. Running tasks then see their contexts cancelled and their results are not recorded, as for any stop.
- **Pending retries.** A task between a failed attempt and its retry has a timer and a recorded attempt. The drain drops the retry and finalises the invocation with the last failure as its final outcome, saved like a retry dropped in the queue (`persist-abandoned-retries`), so the work is not silently half-recorded.

## Risks / Trade-offs

- [A task that never returns keeps the drain waiting until the caller's context ends] → That is the contract of a bounded drain, and the escalation then cancels it.
- [Callbacks that run while draining can call `Drain` or `Stop`] → Both are safe to call concurrently, and a second `Drain` joins the first, as a second `Stop` does.
