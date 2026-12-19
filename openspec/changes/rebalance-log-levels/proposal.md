# Proposal

## Why

Most of crunner's logging was put at debug or trace because the periodic task summary used to provide the info-level picture of what the scheduler was doing. `remove-summary-logging` removes that summary, which leaves two problems:
- A healthy scheduler is silent at info. Starting, stopping, registering, replacing and removing tasks all log at trace, and the only info message is "Task completed".
- An unhealthy high-frequency task floods the log. A task that runs every 250 ms and keeps failing writes four error lines a second, and a task that keeps overrunning its MaxDrift writes a warn line for every skip.

The levels should follow one rule: info and above report changes of state, not individual runs, so their volume does not depend on how often a task runs.

## What Changes

- **BREAKING** (behaviour): log levels and some messages change; see the table in design.md. Code that filters or alerts on crunner's log output must be reviewed. The OpenTelemetry log records, metrics and spans are unchanged.
- **Failed runs** are logged as transitions:
  - warn when a task starts failing (its first failure after a success or after registration);
  - debug for every further failure in the same streak;
  - info when the task recovers (its first success after failures), with the number of failures;
  - error when the task is suspended, as today.

  A panic still logs at error with its stack, on every run, because it is a bug in the task.
- **Drift skips** are logged as transitions: warn for the first skip of a streak, debug for further skips, and info when a run starts again, with the number of runs skipped.
- **New info messages**: scheduler started (with the number of registered tasks) and stopped; task registered, replaced and removed; backfill started and caught up (with the covered range); task recovered; skips ended.
- **Moved down to debug**: a retry attempt that failed and will be retried; a run that fires immediately because its trigger time has passed; Start or Stop called in the wrong state (the caller already gets an error); a registration that races with Stop.
- Trace messages are unchanged.

## Capabilities

### New Capabilities

### Modified Capabilities
- `scheduler-lifecycle`: the "No periodic output" scenario of "Scheduler construction" now allows the scheduler's lifecycle records at info, and still forbids one record per run.

## Impact

- Code: `scheduler.go` (log calls in registration, removal, Start/Stop, `scheduleWindow`, `skipRun`, `startRun`, `applyOutcome`, the run goroutine), plus one new unit field for the backfill start; tests that assert on levels or messages.
- **BREAKING** (behaviour): log levels and messages change, as described above. There are no API changes.
- Dependencies: depends on `remove-summary-logging` (it modifies the requirement as that change leaves it) and lands after `tidy-public-api`, whose branch it is based on.
