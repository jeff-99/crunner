# Proposal

## Why

`Stop(ctx)` cancels the context of every running task and waits for them to return. Work that is cancelled is not reported to the state store: its window stays uncovered and runs again after the next Start. That is the right behaviour for a crash-like stop, but it is the only stop there is, and it is wrong for an orderly deployment. A host that wants to take an instance out of service wants running tasks to finish and be recorded, and nothing new to start. An independent review pointed out that today there is no way to ask for "finish what is running and save it".

## What Changes

- Add `Scheduler.Drain(ctx) error`. It stops everything from starting, drops runs waiting in the ready queue, and lets running tasks finish with their contexts intact. Each finished run is recorded, its callbacks are called, and the task is not scheduled again. When all runs have returned, the scheduler is idle and `Drain` returns nil.
- When the caller's context ends before the runs have finished, `Drain` cancels the remaining tasks as `Stop` would and returns an error wrapping the context's error. The scheduler becomes idle once they have returned.
- Calling `Stop` while a drain is in progress cancels the running tasks at once.
- A retry that was waiting to start is dropped and its invocation is finalised as for a retry dropped in the queue.
- No existing behaviour changes. `Stop` keeps cancelling.

## Capabilities

### New Capabilities

### Modified Capabilities
- `scheduler-lifecycle`: a new requirement for draining the scheduler.

## Impact

- Code: a drain state in the main loop and the lifecycle code in `scheduler.go`, a new exported `Drain` method, tests in `stop_test.go`, and documentation naming the difference between `Drain` and `Stop`.
- API: additive (`Scheduler.Drain`).
- Dependencies: depends on `fix-stop-deadline`, which restructures `beginStop` and the drain goroutine that `Drain` extends, and on `persist-abandoned-retries`, whose finalisation of a dropped retry the drain reuses.
