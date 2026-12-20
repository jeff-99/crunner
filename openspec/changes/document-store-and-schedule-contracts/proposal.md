# Proposal

## Why

Two interfaces that every adopter implements, `StateStore` and `Schedule`, have contracts that are only partly written down, and in one place the documentation is wrong:
- `StateStore`'s documentation says its calls are made on the scheduler's main loop. `Delete` is in fact called on the goroutine of whoever calls `RemoveTask`, so a store has to be safe for concurrent use, and an implementation that relies on the documentation will race.
- `Schedule.Next` is called repeatedly with the same or advancing arguments (including a look-ahead for retries and a catch-up loop), may be called from different goroutines over its lifetime, and receives a context that must be honoured. None of this is stated, so a custom schedule that counts its calls, reads the clock or ignores its context misbehaves in ways that are hard to diagnose.
- The delivery guarantee is described as "at-least-once" without saying what repeats. A task keeps its progress in memory, so a failed save only matters if the process restarts before a later save succeeds; the task then resumes from the older saved point and its first window overlaps a range that already ran, so side effects must be idempotent for an overlapping range, not only for the same invocation ID.
- A nil `SchedulingOption`, or a nil `SchedulerOption` passed to `New`, panics with a nil function call instead of being rejected or ignored.

An independent review listed all of these as things a newcomer cannot learn without reading the source.

## What Changes

- Specify and document the `StateStore` contract: calls may be concurrent and come from more than one goroutine, each receives a context that a store must honour, and a store must be safe for concurrent use. `MemoryStateStore` is.
- Specify and document the `Schedule` contract: `Next` must be deterministic and free of side effects, must tolerate repeated calls with the same arguments, must return a time after the reference time or an error, and must return promptly when its context is cancelled.
- Specify and document what at-least-once means for runs and for the invocation log, and summarise the defaults in one place.
- **BREAKING** (behaviour): a nil `SchedulingOption` makes `RegisterTask` return an error matching `ErrInvalidOption`, and a nil `SchedulerOption` is ignored by `New`, instead of a nil-function panic.

## Capabilities

### New Capabilities

### Modified Capabilities
- `state-persistence`: new requirements for the store's concurrency contract and for the delivery guarantee.
- `schedules`: a new requirement for what a schedule implementation must guarantee.
- `task-registration`: a new requirement that nil options are rejected.
- `scheduler-lifecycle`: a new requirement that nil scheduler options are ignored.

## Impact

- Code: doc comments on `StateStore`, `MemoryStateStore`, `Schedule`, `New` and `WithMaxDrift`; nil checks in `RegisterTask` and `New`; tests.
- **BREAKING** (behaviour): only for programs that passed a nil option, which panicked before.
- Dependencies: none. The concurrency statement matches `fix-removed-task-state-resurrection`, which adds a per-task lock but does not change which goroutines call the store.
