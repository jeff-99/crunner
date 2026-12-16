# Proposal

## Why

A failed run never loses time: its window is merged into the next run. But the failed span is only covered
again at the next tick, which for a long interval (hourly, daily) means hours of delay because of a
transient error. Tasks need a way to retry a failed window promptly, without disturbing the schedule.

## What Changes

- New per-task retry policy (`WithRetry(RetryPolicy{MaxRetries, InitialDelay, Multiplier, MaxDelay})`):
  a failed attempt is retried for the **same window** after an exponential backoff, without jitter.
- An **invocation** becomes the unit of work for one window and consists of one or more **attempts**. The
  retry policy is the inner loop (attempts within an invocation); the existing window logic is the outer
  loop (what the next invocation covers) and is unchanged.
- A retry is only scheduled when its due time is before both the original window end plus MaxDrift and the
  task's next scheduled time. MaxDrift therefore is the retry budget; tasks that want retries raise it.
  When no retry fits, the invocation fails as today (window merged forward, no skip callback).
- While backfilling, retries are bounded by the attempt count only. After an invocation finally fails, the
  existing 500 ms re-run of the same window still happens, as a new invocation.
- New `Permanent(err)` error wrapper: an attempt that returns it is not retried.
- Cancellation by Stop is never retried. Stop, removal or replacement during a backoff drops the pending
  retry without recording a final outcome.
- **BREAKING** (behaviour): counts, error callback, error metrics, last error and the consecutive-failure
  count used for suspension are updated once per invocation, at its final outcome, not per attempt. Without
  a retry policy every invocation has exactly one attempt, so behaviour is unchanged.
- **BREAKING** (API): `Invocation` now denotes the group of attempts for a window; it gains `ID()` and
  `Attempt()`. Annotations stay per attempt. Statistics are frozen for the whole invocation.
- **BREAKING** (API): `InvocationRecord` gains `InvocationID` and `Attempt`; one record is written per
  attempt. A skipped invocation is recorded as attempt 1.
- **BREAKING** (schema): the SQL store gets a migration adding `invocation_id` and `attempt` columns.
- Registration rejects a retry policy with `MaxRetries < 1`, `InitialDelay <= 0`, `Multiplier` between 0
  and 1 or negative `MaxDelay`, and one whose `InitialDelay` is not less than the task's MaxDrift.
- New `crunner.task.retries` metric; attempt and invocation ID on spans and log records.

## Capabilities

### New Capabilities
- `task-retries`: retry policy, invocation/attempt model, retry admission (drift budget, next tick,
  backfill), retryable outcomes, behaviour on Stop, removal and replacement during backoff.

### Modified Capabilities
- `task-execution`: callbacks and failure merging happen at an invocation's final outcome.
- `task-metadata`: an invocation has an ID and attempt number; statistics frozen across attempts;
  annotations per attempt.
- `task-registration`: retry policy validation.
- `task-suspension`: consecutive failures count invocations, not attempts.
- `state-persistence`: one record per attempt with invocation ID and attempt; state updated only at the
  final outcome.
- `sql-state-store`: invocation log stores invocation ID and attempt.
- `telemetry`: retry counter, per-attempt spans, error counter per invocation.

## Impact

- Code: `scheduler.go` (retry state on the scheduling unit, finish path), `invocation.go`, `store.go`,
  `validate.go`, `telemetry.go`, new `retry.go`; `sqlstore` migrations, dialect inserts.
- **Breaking API**: `InvocationRecord` new fields; `Invocation` meaning (group of attempts) and new
  methods; custom `StateStore` implementations receive several records per invocation.
- **Breaking schema**: new SQL migration; hosts that run with migrations skipped must apply it first.
- Dependencies: none added (stdlib only).
- Depends on: no other proposed change. Independent of `add-cron-daemon`.
