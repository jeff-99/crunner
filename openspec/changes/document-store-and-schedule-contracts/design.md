# Design

## Context

The scheduler calls the store from the main loop (`Load` in `restore`, `Record` in `record`) and from the caller of `RemoveTask` (`Delete`), so two calls can be in flight at once, for different tasks and, with a task being removed while another task records, at the same moment. `MemoryStateStore` guards its map with a mutex and `sqlstore` relies on `database/sql`'s pool. `Schedule.Next` is called in `scheduleWindow` for the next window, in a loop for catch-up after a skip, and in `startInvocation` to compute the retry deadline for the window being run.

## Goals / Non-Goals

**Goals:**
- Everything an implementer needs to write a correct store or schedule is in the specification and the godoc.
- Misuse that panics today fails with a clear error.

**Non-Goals:**
- Changing which goroutine calls which method.
- Adding a conformance test suite for third-party stores. That could be a later addition.

## Decisions

- **State the contract as a requirement, not only as a comment.** The specification gets requirements with scenarios, so changes to the concurrency of store calls are visible as spec changes. The godoc repeats them in prose.
- **Define at-least-once precisely.** A running scheduler keeps its progress in memory, so a failed save changes nothing until the process restarts. After a crash, or a restart following a failed save, a task runs again for the window it had not recorded as covered, and because windows start at the saved covered-until point, its first window can overlap a range that already ran. Invocation records can be missing, never duplicated for the same invocation ID and attempt except after a retried save. Host code is therefore asked to be idempotent per range, not per invocation.
- **Nil options.** `RegisterTask` collects an error for a nil option and carries on, so all problems are still reported together. `New` skips a nil `SchedulerOption`, since it has no error to return and ignoring a no-op option is harmless.
- **Defaults are summarised on `New`.** One doc paragraph lists the defaults that today are spread over option comments: drift 30 s, task timeout 30 days, schedule and store timeout one minute, queue size 100, unlimited concurrency, suspension after 10 consecutive failures, in-memory state and discarded log output.
- **`MaxDrift` of zero.** It remains valid. The documentation of `WithMaxDrift` already warns against values near zero; this change adds that a zero drift skips any run that starts even a nanosecond late.

## Risks / Trade-offs

- [Documenting a contract the existing stores already meet could discourage a future change] → The statements are the ones the scheduler needs today, and changing them would be a spec change on purpose.
