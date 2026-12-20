# Design

## Context

A failed attempt that will be retried is recorded by `handleRetry` with the state as it was before the invocation: counts, covered-until and last error change only with an invocation's final outcome. The invocation's final outcome is normally recorded by `handleRunResult` after `applyOutcome` and `record`. When the retry later cannot start, `dispatch` calls `abandonRetry`, which calls `applyOutcome` (updating memory), fires telemetry and the error callback, and goes on to `advanceAfterFailure`. It never calls `record`, so the store keeps the pre-invocation counts. `StateStore.Record(state, run)` always writes a run record along with the state; there is no way to save state alone.

## Goals / Non-Goals

**Goals:**
- The store always reflects an invocation's final outcome, so run limits, resume points and failure history survive a restart.
- The invocation log shows that a retry was dropped.

**Non-Goals:**
- Changing the `StateStore` interface. A state-only method (`Save`) was considered and would be cleaner, but every implementer would have to add it.
- Changing when a retry is dropped, or any retry timing. The review also reported that a queued retry can start after the task's next tick; the spec subjects a queued retry only to the drift check, so that is not changed here.

## Decisions

- **Record an abandoned attempt.** `abandonRetry` calls `record` after `applyOutcome`, with an `InvocationRecord` whose outcome is the new `OutcomeAbandoned`. `record` already fills the task ID, tags, invocation ID, attempt number (the one the retry would have had, already incremented by `handleRetry`), window and expected time. The record carries the final error text and has no start or finish time, because nothing ran. One call saves the new state and the record atomically, like every other record.
- **A new outcome, not a reused one.** Reusing `OutcomeFailed` would add a second failed row for an attempt that never ran, and reusing `OutcomeSkipped` would make drift-skip counts wrong (an abandoned retry is explicitly not a skip). A distinct value is unambiguous in the log and filterable.
- **Record before completion.** `abandonRetry` records before `advanceAfterFailure`, because that path can complete the task (`WithMaxRuns`) or suspend it, and a completed task keeps its saved state.
- **`sqlstore` stores the text `abandoned`.** The column is `NOT NULL` text with no constraint on its values (`sqlstore/dialect.go`), so no migration is needed.

## Risks / Trade-offs

- [A `StateStore` outside this repository that switches over `Outcome` without a default will not know the new value] → It's marked BREAKING and documented on the constant; the project is pre-1.0.
- [The invocation log gains a row that is not an executed attempt] → Its outcome says so, and it has no start or finish time.
