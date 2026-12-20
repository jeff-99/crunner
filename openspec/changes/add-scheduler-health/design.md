# Design

## Context

A task snapshot (`TaskInfo`) is built by `publish` and stored atomically on the unit, so readers never see a half-updated one. Today a failed schedule computation or a failed state load sets `nextRun` to zero and logs, and the only way to distinguish them is the log. Store calls happen in `restore` (load), `record` (record) and `RemoveTask` (delete).

## Goals / Non-Goals

**Goals:**
- A host can build a readiness probe and an alert from the library without parsing logs.
- Reading the health costs no more than reading a snapshot and never blocks the main loop.

**Non-Goals:**
- Changing how or when problems are recovered from (`retry-failed-state-load`).
- A built-in HTTP endpoint. The host decides how to expose the data.

## Decisions

- **`Problem` is an error value on `TaskInfo`.** It carries the actual error so callers can `errors.Is` it, and it is set when `scheduleWindow` or `restore` fails and cleared when scheduling succeeds. Considered: an enum of reasons. The error carries more and needs no new vocabulary.
- **`Health` is a value, computed on demand.** `Health()` iterates the registry like `ScheduledTasks` and reads the published snapshots, counting problems, suspensions and pauses. The store counters are two atomics on the scheduler (`storeErrors`) and a mutex-guarded last error with its time. It is safe from any goroutine.
- **`Ready` is a method, not a field.** `Ready()` is `Running && Parked == 0`. It documents the definition in one place and lets the definition grow, for example to include a recent store failure, without a new field.
- **One counter for store errors with an `operation` attribute.** `crunner.store.errors` increments for each failed `Load`, `Record` and `Delete`. It's the cumulative equivalent of `Health.StoreErrors` for hosts with an OpenTelemetry pipeline.
- **Counting at the call sites.** Each of the three calls already has an error branch that logs; the counter and last error are updated there, in one helper.

## Risks / Trade-offs

- [`Problem` holds an error that may reference large values] → It is the same error the log line already contains, and it is replaced by the next outcome.
- [A cumulative store error count never decreases] → That is what counters are for; the last error and its time show whether it is current.
