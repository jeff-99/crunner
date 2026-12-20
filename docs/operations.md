# Operating crunner

What to expect when a process restarts or a dependency fails, what to watch, and how far one scheduler goes.
The window semantics themselves are in [Windows, skips and backfill](windows-skips-and-backfill.md).

## One process, one writer

crunner runs inside one process. It does not coordinate several instances: two processes that schedule the
same task ID against one state store overwrite each other's progress, and both run the work. To run the
same tasks on more than one instance, give each task to one instance, or elect a leader that runs the scheduler.

## Delivery is at-least-once per window

A window is saved as covered after its run succeeds. If the process ends after the work was done but before the
result was saved, the window runs again after the restart. A task must therefore be **idempotent for a range of
time**, not only for one invocation: because each window starts where the last *saved* window ended, the first
window after a restart can overlap a range that already ran.

A running scheduler continues from its own memory when saving fails, so a failed save changes nothing until
the process restarts before a later save succeeds.

## Restarts and shutdown

- **Stop on a signal, with a deadline.** `Stop(ctx)` cancels the context of every running task, drops queued
  runs, and waits until the tasks have returned or `ctx` ends. Work that was cancelled is not saved: its window
  stays open and runs again after the next start. There is no mode that waits for running tasks to finish
  and saves them; make long tasks watch their context and return promptly.
- **When `Stop` returns an error** because its context ended first, the scheduler has still stopped:
  nothing new starts, and it stays in the stopping state until the stuck work returns. A second `Stop` waits for
  the same shutdown, and `Start` returns an error until it is done. A task, a `Schedule.Next` or a state store
  call that ignores cancellation holds the scheduler in that state. If the process is exiting anyway, the
  error only tells you the shutdown was not clean.
- **After a restart** a task registered under the same ID resumes from its saved covered-until point. Without a
  store (the in-memory default) progress starts over. Tags, retry policies and other options come from the new
  registration, not from the store.
- **Pause and suspension are not saved.** A stop and start ends a pause. A suspended task is scheduled again
  after a restart, and fails and gets suspended again if the cause is still there.

## When the state store fails

| Call | What happens | Where you see it |
|---|---|---|
| Load (when a task is first scheduled) | The task is **stalled**: it does not run, never falls back to fresh state, and the load is retried with a backoff of one second doubling to one minute until it works. | `info.Status == StatusStalled` and `info.Problem`; `Health.Ready()` is false; error log "Failed to load task state; ..." once, then debug |
| Record (after each run) | The error is logged and counted; the scheduler continues from its own memory. | error log "Failed to save task state"; `Health.StoreErrors` and `LastStoreError`; counter `crunner.store.errors{operation="record"}` |
| Delete (`RemoveTask`) | `RemoveTask` returns an error wrapping the store's error; the task is still removed. | the returned error; `crunner.store.errors{operation="delete"}` |

The default logger discards output, so set `WithLogger` and watch `Health` or the counter: a store outage is
otherwise invisible until a restart replays windows.

## Readiness and alerts

`Scheduler.Health()` is cheap, safe from any goroutine and does not wait for the scheduler's loop. A readiness
probe is `Health().Ready()`: running with no stalled task. Alert on stalled tasks (`Health().Statuses`) and on
an increasing `StoreErrors`. A suspended task is an outcome of your failure limit, not a scheduler fault, so it
does not make the scheduler unready; alert on it separately if you need to. See
[observability.md](observability.md) for a probe and for the metrics.

## Tuning

| Setting | Default | When to change it |
|---|---|---|
| `WithMaxDrift` (per task) | 30 s | How late a run may start before it is skipped and its window merged. Raise it for tasks that overrun their interval or retry; lower it to skip instead of queue ("skip if busy"). `0` skips any run that starts even a nanosecond late. |
| `WithMaxConcurrentRuns` | unlimited | Cap how many runs execute at once. Runs wait in a ready queue ranked by priority; waiting counts as drift. |
| `WithTaskTimeout`, `WithTimeout` | 30 days | Bound a run. A task that does not return keeps its slot. |
| `WithScheduleTimeout` | 1 minute | Bounds each `Schedule.Next` call and each state store `Load` and `Record`. |
| `WithMaxConsecutiveFailures` | 10 | After this many failed runs in a row a task is suspended until it is registered again. `0` disables suspension. |
| `WithQueueSize` | 100 | Buffer of the scheduler's internal queues; raise it if many tasks are due at the same moment. |

## Limits and scale

One scheduler is one main loop plus a goroutine per executing run and a timer per waiting task. The loop
handles scheduling decisions and the **state store calls serially**: each run's result is saved on the loop,
so with a database store the loop's throughput is bounded by the store's latency, and a slow store delays
every task. Measure with your store; [benchmarks.md](benchmarks.md) shows what one scheduler does with an
in-memory store and how to run the benchmark yourself.

Not supported, by design: running the same task ID on several processes, and distributed locking.

## Re-running a task

`RunNow` starts an existing task immediately, covering the window up to now; `Pause` and `Resume` hold a task
without losing its progress. `RemoveTask` is different: it deletes the saved state, so use it only to reset a
task. See the last section of [Windows, skips and backfill](windows-skips-and-backfill.md).
