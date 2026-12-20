# Proposal

## Why

`RemoveTask` deletes a task's saved state, and the specification says a run that finishes at the moment of removal "MAY write its state back to the store". The `RemoveTask` documentation admits the same. This is a known race, and it has a consequence: the main loop checks that the task is still registered, then writes the result to the store, while `RemoveTask` on another goroutine unregisters the task and deletes its state. If the write lands after the delete, the state of a removed task is back in the store, and registering the same ID later resumes from progress the host meant to discard, with the old run limit counts and covered-until point.

Removal is how a host resets a task. A reset that can silently fail depending on timing is not something to publish as a guarantee, or to document as "may".

## What Changes

- Writing a task's result to the store and deleting its state become mutually exclusive per task, and the write re-checks that the task is still registered while holding that exclusion. After `RemoveTask` has unregistered a task, no later write for that task reaches the store.
- The "MAY write its state back" sentence of the specification and of the `RemoveTask` documentation is replaced by the guarantee.
- No API changes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `state-persistence`: "Removal deletes saved state" guarantees that no result of the removed task is written after the removal, and gains scenarios for it.

## Impact

- Code: `record` and `RemoveTask` in `scheduler.go`, one new mutex on the scheduling unit, the `RemoveTask` doc comment, and tests in `store_test.go`.
- Behaviour: a late result of a removed task is dropped instead of possibly resurrecting state. `RemoveTask` can wait for an in-flight store write of that task, which the schedule timeout already bounds.
- Dependencies: none.
