# Tasks

## 1. API and validation

- [ ] 1.1 Add `RetryPolicy`, `WithRetry` and a pure `delay(attempt)` helper in new `retry.go` (multiplier 0 means 2, `MaxDelay` cap); verify with a table test in `retry_internal_test.go` covering the exponential, capped and constant scenarios
- [ ] 1.2 Add `Permanent(err)` with `Unwrap`; verify with tests that `Permanent(nil) == nil` and that `errors.Is` reaches the wrapped error through extra `fmt.Errorf("%w")` layers
- [ ] 1.3 Validate the policy in `validate.go` (retries < 1, delay <= 0, multiplier < 0 or in (0,1), negative max delay, `InitialDelay >= MaxDrift`) as `ErrInvalidOption`; verify with registration tests for each scenario in the `task-registration` delta, including the 29s/30s boundary

## 2. Invocation and record model

- [ ] 2.1 Add `ID()` and `Attempt()` to `Invocation`/`InvocationInfo`, reword the doc comments (an invocation has one or more attempts, annotations are per attempt, stats are frozen); verify with a test that a first run reports a non-empty ID and attempt 1
- [ ] 2.2 Add `InvocationID` and `Attempt` to `InvocationRecord` and fill them in `record`, with skips recorded as attempt 1; update existing store tests to the new fields and verify skip and success records carry them

## 3. Scheduler retry loop

- [ ] 3.1 Add invocation ID, attempt and retry deadline to the scheduling unit; `scheduleWindow` starts a new invocation and computes `min(windowEnd+MaxDrift, nextTick)` (none while backfilling); verify with a synctest test that each new window gets a new ID
- [ ] 3.2 Decide `retry` in the run goroutine (policy, attempts left, not permanent, not cancelled by Stop, due before the deadline or backfilling) and skip callbacks for retried attempts; verify with synctest tests for "Retried attempts do not call back" and "Error callback after the last attempt"
- [ ] 3.3 In `handleRunResult`, record a retried attempt without changing state or `consecutiveFailures` and arm the retry timer for the same window; verify with synctest tests for "Retry within budget", "Retry beyond MaxDrift", "Retry would pass the next tick", "Merge after the last retry" and "Every attempt recorded"
- [ ] 3.4 Finalise a retry that is too late in the queue via `abandonRetry` (async error callback, counts, suspension, merge forward, no skip callback or boost); verify with synctest test "Retry dropped in the queue" using `WithMaxConcurrentRuns(1)`
- [ ] 3.5 Backfill: policy retries bounded only by attempts, then the existing 500ms re-run as a new invocation; verify with synctest tests "Backfill retries then re-runs", "Backfill retry succeeds" and "Stuck backfill with retries"
- [ ] 3.6 Retryable outcomes: panics and task timeouts retried, `Permanent` and Stop cancellation not; verify with synctest tests for each `Retryable outcomes` scenario
- [ ] 3.7 Stop/remove/replace during backoff drops the retry and writes nothing; verify with synctest tests "Stop during backoff" and "Removed during backoff"
- [ ] 3.8 Stats frozen and annotations per attempt; verify with tests "Statistics frozen across attempts", "Retry reports its attempt" and "Retry starts empty"
- [ ] 3.9 Suspension counts invocations; verify with tests "Retried attempts do not count" and "Success on a retry resets the count", and check that the existing suspension tests pass unchanged

## 4. Telemetry

- [ ] 4.1 Add span attributes for invocation ID and attempt, a `crunner.task.retries` counter, a warn log for retried attempts, and limit the run counter and error log to final outcomes and drift to attempt 1; verify with `telemetry_test.go` cases "Span per attempt", "Retries counted separately" and "Retry log"

## 5. SQL store

- [ ] 5.1 Add migration 2 (columns `invocation_id`, `attempt` default 1, index) for PostgreSQL, SQL Server and SQLite, and write the fields on insert; verify with `sqlstore` tests "Attempts grouped by invocation", "Existing rows after upgrade" (apply migration 1, insert, upgrade) and the existing migration tests on every dialect

## 6. Docs and verification

- [ ] 6.1 Document retries in `docs/windows-skips-and-backfill.md` (inner/outer loop, MaxDrift as the retry budget, its effect on overruns, the backfill interaction) and in the `WithRetry` and `Permanent` doc comments; verify by reviewing them against the `task-retries` spec
- [ ] 6.2 Run `go vet ./...` and `go test -race ./...` in the root and `sqlstore` modules; all pass
