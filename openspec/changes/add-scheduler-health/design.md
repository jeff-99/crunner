# Design

## Context

A task snapshot (`TaskInfo`) is built by `publish` and stored atomically on the unit, so readers never see a half-updated one. It carries `Running`, `Queued` and `Suspended` booleans and a next-run time that is zero while the scheduler is not running, while a run executes and when the schedule or the state load failed. A failed schedule computation or state load only logs, and store calls happen in `restore` (load), `record` (record) and `RemoveTask` (delete).

## Goals / Non-Goals

**Goals:**
- One answer to "what is this task doing", with no way for fields to disagree.
- A host can build a readiness probe and an alert from the library without parsing logs.
- Reading a snapshot or the health costs no more than today and never blocks the main loop.

**Non-Goals:**
- Changing how or when problems are recovered from (`retry-failed-state-load`).
- A built-in HTTP endpoint. The host decides how to expose the data.

## Decisions

- **A single status replaces the booleans.** `TaskStatus` is an `int` type with a `String()` method, like `Outcome` and `CompletionReason`. `publish` derives it from the unit's fields in one place, with this precedence: running, queued, suspended, stalled, waiting, idle. Keeping the booleans next to it would leave two ways to ask one question, and the project's rule is that breaking changes replace the old API outright.
- **What each status means.** `Idle`: registered, but the scheduler is not running or the task has not been scheduled yet. `Waiting`: scheduled, with a pending timer. `Queued`: due and waiting for a slot. `Running`: a run is executing. `Suspended`: stopped after too many failures. `Stalled`: registered but not scheduled because computing its next run or loading its state failed.
- **A task waiting for a retry is `Waiting`.** The retry has a timer and a next-run time, like any scheduled run.
- **`Problem` is an error value.** It carries the actual error so callers can `errors.Is` it. It is set when `scheduleWindow` or `restore` fails and cleared when scheduling succeeds, and it is non-nil exactly when the status is `Stalled`.
- **`Health` is a value computed on demand.** `Health()` iterates the registry like `ScheduledTasks` and counts the published snapshots per status into a map, so new statuses show up without changing `Health`. The store counters are an atomic count and a mutex-guarded last error with its time. It is safe from any goroutine.
- **`Ready` is a method.** `Ready()` is "running and no task is stalled". A method documents the definition in one place and lets it grow, for example to include a recent store failure, without a new field.
- **One counter for store errors with an `operation` attribute.** `crunner.store.errors` increments for each failed `Load`, `Record` and `Delete`, from the same helper that records the last error.
- **The gauges read the status.** The registered, active and queued gauges in `telemetry.go` count snapshots with the matching status instead of reading booleans.

## Risks / Trade-offs

- [A precedence order hides combinations, such as a task that is both suspended and queued] → Such combinations cannot occur today: a suspended task has no timer and no queued run, and a stalled task has neither.
- [Every caller of the removed booleans must change] → It is a mechanical rewrite listed in the migration, in a pre-1.0 library.
- [`Problem` holds an error that may reference large values] → It is the same error the log line already contains, and the next outcome replaces it.
