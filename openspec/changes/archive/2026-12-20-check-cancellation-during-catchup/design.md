# Design

## Context

`scheduleWindow` computes a task's next window. After a skip or a failed window it knows the end of the missed window (`skippedEnd`) and steps: `for !end.After(now) { end = Next(start, &end) }`, checking that each step advances. The loop runs on the main loop goroutine with a context that is cancelled when the scheduler stops and, separately, bounds each computation with the schedule timeout.

## Goals / Non-Goals

**Goals:**
- A stop is not delayed by a catch-up in progress.

**Non-Goals:**
- Making catch-up faster. A fast path for the built-in schedules was considered and left out.
- Changing the schedule timeout. It keeps bounding each `Next` call through the context it already passes.
- Re-reading the clock after a slow computation. The timer delay is still measured from the time the computation started.

## Decisions

- **Check the scheduler context, not the timeout context.** The check in each iteration uses the scheduler's context (`schedCtx`), which only ends on Stop. Using the timed context would make a long catch-up fail with a deadline error after one minute and park the task, which changes behaviour for an extreme case that works today.
- **A stop ends the computation quietly.** When the loop returns because `schedCtx` is done, `scheduleWindow` returns without logging an error or recording a schedule failure, as it already does when it finds the scheduler no longer running. The task is rescheduled by the next Start.

## Risks / Trade-offs

- [A catch-up that is long but not stopped still blocks other tasks] → Unchanged and accepted for now. The built-in schedules could be given a constant-time path later without changing behaviour.
