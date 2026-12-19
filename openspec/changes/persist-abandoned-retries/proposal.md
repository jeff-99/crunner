# Proposal

## Why

When a retry waits in the ready queue longer than its drift budget, the scheduler drops it: it is not executed, and the invocation's final outcome becomes the failure of its last executed attempt. The scheduler updates its in-memory counts for that final outcome, but never passes them to the state store. An independent review reproduced the consequence: with one concurrent slot and `WithMaxRuns(1)`, the dropped retry completed the task in memory while the store still held a count of 0. After a restart the run limit no longer held and the task ran again.

The same gap loses the invocation's covered-until point, failure count and last error for every abandoned retry until the next run of that task is recorded, and leaves no trace in the invocation log that a retry was dropped.

`abandonRetry` documents "Nothing is recorded: the failed attempt already was". That is true of the attempt row, but the attempt was recorded with the counts from before the invocation's final outcome, so the final outcome never reached the store.

## What Changes

- When a retry is dropped in the queue, the scheduler saves the task's state with the invocation's final outcome applied, in the same store call as a record of the dropped retry.
- **BREAKING** (API): a new `Outcome` value, `OutcomeAbandoned`, with `String()` "abandoned". A `StateStore` that switches over `Outcome` must handle it. The record has the invocation ID, the attempt number the retry would have had, the window and the expected time, the error text of the failure that became final, and no start or finish time.
- `sqlstore` maps `OutcomeAbandoned` to the text `abandoned`. No schema change: the outcome column holds text.
- No other behaviour changes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `state-persistence`: "Recording runs and skips" also covers a retry dropped in the queue, and "Invocation record contents" lists the abandoned outcome and its fields.

## Impact

- Code: `abandonRetry` in `scheduler.go`, `Outcome` in `store.go`, `outcomeText` in `sqlstore/store.go`, with tests in `retry_test.go`, `store_test.go` and `sqlstore/store_test.go`.
- **BREAKING** (API): new `Outcome` constant. Existing stored rows are unaffected.
- Dependencies: none. Independent of the other correctness changes.
