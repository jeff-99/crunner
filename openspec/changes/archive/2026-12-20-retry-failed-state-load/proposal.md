# Proposal

## Why

When loading a task's saved state fails, the scheduler logs the error and leaves the task registered but not scheduled "until the next Start". A transient problem, such as a database failover, a connection that timed out or a brief network partition at the moment a task was registered, therefore parks the task indefinitely while the scheduler keeps running. Nothing retries, the task never runs again until the host restarts the scheduler or registers it again, and by default the only trace is a log line that the default logger discards. An independent review flagged this as an operational risk for anyone using the SQL store.

A task that depends on persistence should recover when persistence does.

## What Changes

- **BREAKING** (behaviour): after a failed load, the scheduler retries the load itself, with exponential backoff from 1 second up to 1 minute, for as long as the scheduler runs and the task stays registered. When a load succeeds, the task is scheduled from its saved state as before.
- The first failure of a streak is logged at error and later ones at debug; the recovery is logged at info.
- While a load is failing, the task is still not scheduled and does not fall back to fresh state, and its snapshot still reports no next run time.
- Stop, removal and replacement cancel the pending retry.
- No API changes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `state-persistence`: "Failed load" replaces "retried the next time the scheduler is started" with a backoff retry, and gains scenarios for recovery and cancellation.

## Impact

- Code: `restore` and the main loop in `scheduler.go`, a new channel for load retries, and tests in `store_test.go`.
- **BREAKING** (behaviour): a task whose state failed to load is no longer parked until the next Start. Hosts that relied on the task staying parked have no way to rely on it staying parked, and none should.
- Dependencies: should land after `fix-duplicate-initial-scheduling`, which changes how the main loop handles scheduling requests. Load retries use their own channel so that the duplicate-request check does not drop them.
