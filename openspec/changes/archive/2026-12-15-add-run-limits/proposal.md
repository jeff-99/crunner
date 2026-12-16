## Why

`WithNotAfter` is accepted and stored in `SchedulingOptions.NotAfter` but never read: tasks keep running past it. There is also no way to say "run this at most N times" (gocron v2 `WithLimitedRuns`). A task that reaches such a limit has to stop without losing its history: it must not be treated like `RemoveTask`, which deletes the saved state.

## What Changes

- Implement `NotAfter`: no run whose trigger window ends after NotAfter is executed; the task completes instead. Backfill also stops at NotAfter. A merged window (after a drift skip, a failure or a long outage) that ends after NotAfter is not run either, so the part of it before NotAfter is dropped.
- Add `WithMaxRuns(n int)`: the task completes once its run count reaches n (successful or failed runs; runs skipped for drift do not count). The count is the persisted one, so the limit holds across restarts and re-registrations.
- A task that reaches either limit **completes**: it stops being scheduled and is dropped from the scheduler's memory, so tasks that are created without end do not accumulate. Completion never deletes saved state or the run log; only `RemoveTask` does.
- Add `WithCompletedCallback`, called once when the scheduler completes a task, with a snapshot of the task and the reason (`CompletedMaxRuns` or `CompletedNotAfter`). It is the hook for a host that wants to purge the task's history itself. The removed callback is not called.
- Registering the ID of an already-completed task completes it again from its saved state without running it. Raising the limit on re-registration continues the task.
- `RegisterTask` returns an error when MaxRuns is not positive or the completed callback is nil.
- **BREAKING (behavioural)**: `WithNotAfter` starts having an effect for anyone passing it today.

## Capabilities

### New Capabilities

### Modified Capabilities
- `task-registration`: validation of the MaxRuns option and of a nil completed callback.
- `task-execution`: run limits (NotAfter, MaxRuns), completion of limited tasks without deleting history, and the completed callback.

## Impact

- `scheduler.go`: `SchedulingOptions` gains `MaxRuns` and `OnCompleted`; `scheduleWindow` checks NotAfter against the computed window end and MaxRuns against the restored or current count; completion drops the unit on the main loop.
- `validate.go`: positive MaxRuns, non-nil completed callback. The existing NotAfter-after-NotBefore check stays as it is.
- `store.go`: no change. Completion is derived from saved state (`Count`, `CoveredUntil`) and the options, so no field or schema is added.
- API: additive `WithMaxRuns`, `WithCompletedCallback`, `CompletedCallback`, `CompletionReason`.
- Docs: `docs/windows-skips-and-backfill.md` gains a section on limits.
- Dependencies: none. Shares the "complete a task without deleting its history" helper and the completed callback with `add-one-time-schedule`; `add-one-time-schedule` builds on this change and adds the completion reason `CompletedScheduleExhausted`, so this one lands first.
