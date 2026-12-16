# Design

## Context

See proposal.md for motivation and `specs/task-retries` for the behaviour. Relevant current state:

- `handleRunResult` (main loop) updates counts and `consecutiveFailures`, records the run, then either
  reschedules (success), suspends, re-runs a backfill window via `retryPending` + `backfillRetryDelay`, or
  merges the failed window forward with `scheduleWindow(su, &failedEnd)`.
- The success/error callbacks run **in the run goroutine**, before the result reaches the main loop. So the
  decision "is this the final attempt?" must be known in the goroutine, before callbacks fire.
- `newInvocation` builds stats from `su.meta` at start time; meta only changes in `handleRunResult`.
- `tooLate` measures drift from `meta.ExpectedTriggerTime`, which for a caught-up window is the window end
  and for a backfilling window is the time it was scheduled (and backfilling windows are never too late).

## Goals / Non-Goals

**Goals:**
- Inner retry loop with no change to the outer window logic (`scheduleWindow`, merge, backfill re-run).
- Retry decisions computed without extra store or schedule calls in the run goroutine.

**Non-Goals:**
- Jitter, a retry predicate, a scheduler-wide default policy, persisting retry state across restarts.
- Bounding a retry's run time (an overrunning retry is a normal overrun).

## Decisions

### Inner/outer loop
An invocation is the unit between two `scheduleWindow` calls. The scheduling unit gains
`invocationID string` and `attempt int`, set by `scheduleWindow` (new `rand.Text()` ID, attempt 1) and
advanced by a retry (attempt+1, same ID, same `meta` window and expected time). Everything that today
happens "after a run" now happens "after an invocation's final attempt"; a non-final attempt only records
and arms a retry timer. Alternative considered: a separate retry queue outside the unit — rejected,
the unit already owns timer, queueing and ranking, and retries must obey the same slot/queue rules.

### Retry deadline is fixed when the invocation starts
On attempt 1, `scheduleWindow` stores `retryDeadline`:
- backfilling: none (only the attempt count bounds retries);
- otherwise `min(windowEnd + MaxDrift, nextTick)` with `nextTick = schedule.Next(windowStart, &windowEnd)`,
  computed on the main loop with the schedule timeout, like every other `Next` call.

The goroutine then decides `retry := policy != nil && attempt <= MaxRetries && !permanent &&
!stoppedBy(schedCtx) && (backfilling || finished+delay(attempt) < retryDeadline)`. This keeps
`schedule.Next` off the run goroutine and makes the decision a pure function, easy to unit-test.
A `Next` error while computing the deadline means no retries for that invocation (logged), rather than
failing the schedule. Alternative: decide in the main loop and move callbacks there — rejected, it would
change where callbacks run and their context/span.

### Callbacks and the result message
`runResult` gains `retry bool` and `retryAt time.Time`. When `retry` is set the goroutine invokes no
callback and logs at warn; otherwise behaviour is today's. In `handleRunResult`:
- `retry`: no count/meta change, `record` with current (unchanged) state + attempt record, `attempt++`,
  arm a timer for `retryAt` that feeds `tasksIn` like a normal timer. `retry` is a hint: if the unit is no
  longer registered or the scheduler is stopping, nothing is armed.
- otherwise: today's path. `retryPending`/`backfillRetryDelay` stay for the outer backfill re-run.

### Retry dropped in the queue (E3)
`processTask`/`dispatch` call `tooLate`; for `attempt > 1` a too-late result goes to a new
`abandonRetry` instead of `skipRun`: it finalises the invocation with the last attempt's error (kept on
the unit as `lastAttemptErr` + `lastAttemptInv`), runs the error callback asynchronously (tracked by `wg`,
like skip callbacks, since there is no run goroutine), updates counts/suspension and merges forward. It
writes no extra record: the failed attempt was already recorded. The fairness boost is untouched.

### Permanent errors
`Permanent(err) error` returns an unexported `*permanentError` with `Unwrap`; detected with `errors.As`.
Callbacks, store and telemetry get the error exactly as returned. A panic is never permanent.

### Stop, remove, replace during backoff
The retry timer is the unit's `timer`, so the existing Stop/remove/replace paths already stop it and drop
queued runs. On the next Start, `scheduleWindow` starts a new invocation (new ID, attempt 1) from
`coveredUntil` — no extra state. Attempts cancelled by Stop return a context error; `stoppedBy(schedCtx)`
(scheduler context done) suppresses the retry, distinguishing it from a task timeout, which only cancels
the task's own child context.

### Validation
`validate.go` checks the policy fields and `InitialDelay < effective MaxDrift` (the MaxDrift option after
defaults), joining errors with the existing `ErrInvalidOption`.

### Store and schema
`InvocationRecord` gains `InvocationID string` and `Attempt int`; `record` fills them from the unit.
`sqlstore` gets migration 2: `ALTER TABLE <prefix>invocations ADD invocation_id <varchar(64)> NULL` and
`ADD attempt INT NOT NULL DEFAULT 1`, per dialect, plus an index on `(task_id, invocation_id)`. Migration 1
is never edited. Old rows read back with empty ID and attempt 1.

### Telemetry
Span attributes `crunner.invocation.id`, `crunner.invocation.attempt`. New counter
`crunner.task.retries` (task ID). The run counter and error log are emitted only for final outcomes; the
drift histogram only on attempt 1; duration on every attempt.

## Risks / Trade-offs

- [Raising MaxDrift for retries also makes overruns run late instead of skipping] → documented in
  `docs/windows-skips-and-backfill.md` and the `WithRetry` doc comment.
- [Custom `StateStore`s now get several records per invocation and new fields] → breaking change called
  out in the proposal; records stay one-per-execution, so log-style stores keep working.
- [The deadline uses `nextTick` from attempt 1; a cron schedule cannot change mid-invocation] → none
  needed, a replacement is a new registration.
- [A retry that waits in the queue is finalised from the main loop, so its error callback runs outside a
  run goroutine with the scheduler context, not the attempt's span] → acceptable; documented on
  `ErrorCallback`.
- [Hosts running `sqlstore` with migrations disabled fail at construction until migration 2 is applied] →
  existing behaviour for schema changes; called out in the proposal.

## Migration Plan

Upgrade the library; `sqlstore` applies migration 2 on construction. Rollback to the previous version
fails on a migrated database ("unknown migration version"), by the existing rule; drop the two columns and
the version row to roll back manually.
