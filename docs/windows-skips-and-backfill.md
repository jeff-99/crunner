# Windows, skips and backfill

How crunner decides what to run, what to skip, and what to catch up on, in every situation that
matters: overruns, queueing, restarts, failures, and backfill. The normative requirements live in
`openspec/specs/` (`task-execution`, `state-persistence`, `run-admission`); this page explains them
together, with timelines. Examples were checked against the scheduler (see "Verified timelines").

## 1. Vocabulary

| Term | Meaning |
|---|---|
| **Window** | The time range `[Start, End)` a run is responsible for. Handed to the task as `inv.Window()`. |
| **Covered-until** | End of the last *successful* window. It is the start of the next window and the only progress that is persisted. |
| **Expected trigger time** | The window's `End`. A run is "on time" when it starts at the window end. |
| **Drift** | `actual start - expected trigger time`. |
| **MaxDrift** | How much drift a run tolerates (default **30s**). Strictly greater than MaxDrift means skip; equal runs. |
| **Schedule grid** | The sequence of points the schedule produces (`prev end + interval`, or a cron expression). Window ends are always on this grid, independent of when runs actually happened. |
| **Backfilling** | A per-window state, not a mode: a window is backfilling when backfill is enabled and its `End` is already in the past at the moment it is scheduled. |

## 2. The core loop

For one task, always one window at a time:

1. **Compute the next window** (only after the previous run has finished, been skipped, or failed).
   It starts at covered-until and ends at the next grid point.
2. **Arm a timer** for the window end (backfilling windows: fire now).
3. **Timer fires** -> if the window is not backfilling and `now - End > MaxDrift`, **skip**. Otherwise
   the run joins the ready queue.
4. **Dispatch.** When a slot is free (`WithMaxConcurrentRuns`, default unlimited) the run starts.
   Drift is **checked again here**, so time spent waiting in the queue counts.
5. **Run finishes** -> success advances covered-until to the window end and the next window is computed.

Consequences worth internalising:

- A task never overlaps itself. The next window is only computed *after* the current run returns, so
  an overrun delays the next run instead of running in parallel.
- Window ends sit on the grid. A late start does not shift later windows.
- Only success moves covered-until. Skips and failures leave it where it was.

## 3. When MaxDrift counts, and when it does not

| Situation | MaxDrift checked? | Result |
|---|---|---|
| Normal on-time window | yes (drift ~0) | runs |
| Timer fires late (process paused, host suspended) | yes | runs if late <= MaxDrift, otherwise skip |
| Previous run overran, so this window is already due when computed | **yes, without backfill** | runs if late <= MaxDrift, otherwise skip |
| Window waited in the ready queue for a free slot | yes (checked again at dispatch) | same |
| First window after restart, task has saved state | yes | on time or within MaxDrift: original window runs; beyond: skip and merge forward |
| **Backfilling window** (backfill on, window end already past when scheduled) | **no, never** | always runs, immediately, no skip callback |
| Backfill retry of a failed window | no | runs 500 ms after the failure |
| Backfill-enabled task whose window end was still in the future when scheduled, timer then fires late | yes | normal drift rules (it is not backfilling) |
| Window merged after a failure on a caught-up task | yes | the merged window ends in the future, so normal drift rules apply |

Two things people trip over:

- **With backfill enabled, an overrun is not a skip.** A window whose end has already passed when it
  is scheduled (e.g. the previous run took longer than the interval) is, by definition, backfilling,
  so it runs instead of being drift-checked. Backfill effectively turns "skip if busy" into "run every
  window, however late".
- **MaxDrift is not a run timeout.** It only decides whether a *start* is too late. A run that is
  already executing is never cut off by it (see `WithTimeout`).

`WithMaxDrift` doubles as the overlap policy. A generous value means "run late rather than skip"; a
small value (about 1s) means "skip if still busy". Avoid values near 0, because timer jitter would then
skip runs that were not overrunning.

## 4. What a skip does

A skip is a decision *not* to execute a window. When it happens:

- The task function is **not** called.
- The skip callback is called **once**, asynchronously (it never blocks scheduling; `Stop` waits for it).
  The removed callback is not called.
- A record with outcome `skipped` is written to the store. Its window and `expected_at` describe the
  **skipped** window; `skipped_at` is when the decision was made (not when the window was due);
  `started_at` and `finished_at` are empty.
- **Covered-until does not move.** Nothing was done.
- The task's consecutive-skip count goes up by one. With a concurrency limit this raises its queue
  priority by 1 per skip, capped at +5, until one of its runs starts.
- The **next window starts at the skipped window's start** and ends at the **first grid point after
  now**. So the skipped time is not lost: it is folded into one larger window that the next run
  receives. No part of the timeline is left uncovered.

### One skip can stand for many missed grid points

If several grid points passed while the task was unable to run (a long outage, a long pause), the
scheduler does **not** evaluate each one against MaxDrift. It records one skip for the first missed
window and merges everything up to now into the next window. You get:

- one `skipped` record (the first missed window),
- one skip callback and one skip metric,
- one run with a big window.

So a skip count is "number of times the scheduler gave up on a window", not "number of intervals
missed". Wall-clock time lost is visible in the next run's window, or in `skipped_at - expected_at`.

### Real example

A 5s task (`MaxDrift` 2.5s), stopped about 15:10:00 and restarted at about 15:12:28:

```
id  outcome    expected_at   started_at    skipped_at    window_start  window_end
413 succeeded  15:09:59.868  15:09:59.869                15:09:54.868  15:09:59.868
417 skipped    15:10:04.868                15:12:28.688  15:09:59.868  15:10:04.868   <- first missed window, decided at restart
422 succeeded  15:12:29.868  15:12:29.868                15:09:59.868  15:12:29.868   <- one run covers the whole outage
```

Row 417 is the only trace of ~29 missed grid points. Row 422's window (`15:09:59.868 -> 15:12:29.868`)
is where the gap actually shows.

And an overrun skip on the same task (rows 428/429):

```
428 succeeded  expected 15:12:39.868  started 15:12:39.878  finished 15:12:47.880
429 skipped    expected 15:12:44.868  skipped_at 15:12:47.891    (window 15:12:39.868 -> 15:12:44.868)
432 succeeded  window 15:12:39.868 -> 15:12:49.868          <- merged window, covers the skipped one
```

Run 428 returned at 15:12:47.88. The next window (`...39.868 -> ...44.868`) was already due; drift was
3.02s, above 2.5s, so it was skipped and merged into the next one.

## 5. Without backfill

### 5.1 Overrun

Interval 10s, MaxDrift 5s:

- Run for `[10s,20s)` starts at 20s and takes 12.5s. The next window `[20s,30s)` is due at 30s, but the
  run returns at 32.5s: 2.5s late, within MaxDrift. It **runs immediately with its original window**.
- Same task, run takes 19s (starts 40s, returns 59s): window `[40s,50s)` is 9s late, so it is **skipped**
  and the next run has window `[40s,60s)`, triggered at 60s.

Tasks that routinely overrun by more than MaxDrift get skipped on a regular basis. That is the "skip
if busy" policy working as designed; raise MaxDrift if you want them to run late instead.

### 5.2 Queue wait (`WithMaxConcurrentRuns`)

A due run waits in the ready queue when all slots are taken, ordered by effective priority, then by
least time left before its drift limit, then by arrival. Waiting counts as drift:
at dispatch, if `now - End > MaxDrift` the run is skipped, otherwise it starts with its original window.

### 5.3 Restart with saved state

The state store holds covered-until. After a restart the first window starts there.

| Downtime | Outcome |
|---|---|
| Short; first window is late by <= MaxDrift | Runs immediately with its **original window** |
| Longer than MaxDrift | The first missed window is **skipped** (one callback, one record) and the next window spans from covered-until to the next grid point after now |

Example (interval 10s, MaxDrift 30s), last success covered `[0s,10s)`. Restart at 15s: window `[10s,20s)`
is not late, normal. Restart at 83s: window `[10s,20s)` is 63s late, so it is skipped and the next
run has window `[10s,90s)`, triggered at 90s.

A run that was *in flight* when the process stopped never marked its window covered, so that window is
covered again after the restart (subject to the same drift rule).

### 5.4 Restart without a state store, or with the default one

The default store is in-memory. A new process then has no covered-until: the first window starts at
registration (or `Start`), so **downtime is not noticed and nothing is caught up or skipped**. To resume across
process restarts you must pass a persistent store (`WithStateStore`, e.g. `sqlstore`).
`Stop` followed by `Start` in the same process keeps progress with any store.

### 5.5 Failures

A run that errors, panics, times out, or is cut off by `Stop` does not cover its window. On a task that
is not backfilling:

- the next window starts at the failed window's start (it is merged into the next one), and ends at the
  first grid point after the failure was handled,
- **no skip callback** is called and the queue priority boost is unchanged (a failure is not a skip),
- windows keep growing while runs keep failing: `[10s,20s)` -> `[10s,30s)` -> `[10s,40s)` ...
- a later success closes the whole window.

After `WithMaxConsecutiveFailures` (default 10) failures in a row the task is suspended, regardless of
backfill, and stays unscheduled until it is registered again. The suspend callback fires once.

### 5.6 Retries

`WithRetry` adds an inner loop. An **invocation** is the work for one window and has one or more
**attempts**; the window logic above is the outer loop and does not change. A failed attempt (error, panic
or task timeout, but not `Permanent` errors or a cancellation by `Stop`) is retried for the **same window**
after `InitialDelay * Multiplier^(n-1)` (capped by `MaxDelay`, no jitter), as long as retries are left and
the retry is due **before both** `windowEnd + MaxDrift` and the next grid point after the window end.
MaxDrift is therefore the retry budget, and a task that retries needs a MaxDrift greater than its
`InitialDelay` (checked at registration). A raised MaxDrift also lets an overrunning task run late instead
of being skipped.

- Callbacks, counts, the last error, suspension and the merge of the failed window happen once, at the
  invocation's final outcome. Attempts that are retried only write a record.
- When no retry fits, the invocation fails as in 5.5: its window is merged into the next one, with no skip
  callback.
- A retry that waits in the queue (`WithMaxConcurrentRuns`) beyond MaxDrift measured from the window end is
  dropped, not skipped; the last attempt's failure is the final outcome. The scheduler saves that final
  outcome (counts, covered-until point, last error) and records the retry that did not run with the outcome
  `abandoned`, the attempt number it would have had and no start or finish time, so a run limit reached this
  way survives a restart.
- `Stop`, removal or replacement during a backoff drops the retry. After a restart the window is covered by
  a new invocation (new ID, attempt 1).
- Each attempt has its own span and record; `inv.ID()` is shared by all attempts, `inv.Attempt()` counts
  from 1, statistics are frozen for the whole invocation and annotations belong to one attempt.

## 6. With backfill

Backfill needs `WithBackfill()` **and** `WithNotBefore(t)`; backfill without NotBefore is rejected at
registration (`ErrInvalidOption`).

### 6.1 Where does it start?

| Situation | First window starts at |
|---|---|
| Saved state exists | **covered-until** (saved state always wins over NotBefore) |
| No saved state | `NotBefore` |

NotBefore is therefore only an *origin for the very first run ever*. After that it plays no role at all, and
you do not need to move it forward on redeploys. A task replaced by a new registration with the
same ID also continues from saved state.

### 6.2 Catching up

While a window's end is in the past, the task is backfilling:

- the run fires **immediately** (expected trigger time is set to *now*, so drift is zero),
- MaxDrift is **not applied**, no run is skipped and the skip callback is never called,
- windows run **back to back, one at a time**, each with its **own natural window** (e.g. 5s), not merged,
- concurrency limits and queue ranking still apply, so a backfilling task can wait for a slot. It gets
  no priority boost, since it is never skipped, so a higher-priority always-due task can starve it,
- when a window's end is in the future, backfilling stops; that window waits for its end and normal
  timing and drift rules take over.

### 6.3 Failures during backfill

A failed backfill run is **retried for the same window** (same start and end) 500 ms later (fixed, not
configurable), indefinitely. A window that always fails therefore blocks the whole backfill; only the
consecutive-failure suspension (`WithMaxConsecutiveFailures`) ends it. Contrast with 5.5, where a caught-up
task merges the failed window forward and moves on. After a successful retry, backfill continues with the
next window immediately.

With a retry policy (5.6) the attempts of an invocation come first, bounded only by the attempt count (no
MaxDrift or next-tick limit). When the invocation finally fails, the same window runs again 500 ms later as a
new invocation, and the consecutive-failure count rises by one per invocation, not per attempt.

### 6.4 Backfill, caught up, then the scheduler goes down

This is the case that is easy to get wrong. Backfill is not a one-time phase that ends and is gone; it is
evaluated for **every window**. So after the task has caught up, was running normally, and the process
stops for a while:

1. State holds covered-until = end of the last successful window.
2. On restart the first window starts there.
3. If that window's end is already in the past, the window is backfilling: it runs immediately and
   **MaxDrift is not consulted**. So are all following windows up to now. Every missed window runs.
4. The first window whose end is in the future waits for its end and is drift-checked normally again.

Example (interval 10s, MaxDrift 2s, last success covered `[20s,30s)`, process stopped at 35s, restarted at 95s):

| | no backfill | backfill |
|---|---|---|
| `[30s,40s)` ... `[80s,90s)` (6 windows) | one skip (callback x1), merged | **6 runs** at 95s, each with a 10s window |
| First run after restart | window `[30s,100s)` at 100s | `[30s,40s)` immediately |
| Then | `[100s,110s)` at 110s ... | `[90s,100s)` at 100s, `[100s,110s)` at 110s ... |
| Skip callback calls | 1 | 0 |

A restart that is **shorter than one window** is not a catch-up: if the window end is still in the future
at restart, it is scheduled normally for its end, whether or not backfill is on.

A subtle point at the edge: if the restart lands just after a window end (say 3s past), then:

- backfill on: the window is backfilling and runs at once (3s late is fine),
- backfill off: the same window runs at once only if 3s <= MaxDrift; otherwise it is skipped.

## 7. Backfill that never catches up

Backfill advances one window per run. If one run takes longer than one window, the task falls further
behind with each run, and never reaches "window end in the future". With backfill enabled this also happens
during normal operation: an overrun makes the next window already due, hence backfilling, hence immune to
MaxDrift, so lag accumulates silently instead of being skipped.

Example: interval 10s, runs take 15s, MaxDrift 1s, backfill from t=0, 100s observed:

| | no backfill | backfill |
|---|---|---|
| Runs | 5 runs, windows grow to 20s | 7 runs, every window exactly 10s |
| Skips | 4 (every other window) | **0** |
| Lag at 100s | bounded | ~40s and growing 5s every run |

If the work per window is not reliably shorter than the interval, either do not enable backfill (you get
bounded skip-and-merge instead), make the work cheaper, or lengthen the interval.

## 8. Run limits

`WithNotAfter` and `WithMaxRuns` end a task. A task that reaches either limit **completes**: it is no
longer scheduled and is dropped from the scheduler (it disappears from `ScheduledTasks`), so tasks that are
created without end do not pile up. Completion keeps the task's saved state and run log; only `RemoveTask`
deletes them. The removed callback is not called; `WithCompletedCallback` is, once, with a `TaskInfo`
snapshot and the reason (`CompletedMaxRuns` or `CompletedNotAfter`). A host that wants the history gone
calls `StateStore.Delete` from that callback.

- **NotAfter** compares against the window end, inclusive: a run whose window ends exactly at NotAfter
  still runs, the first window that ends after it completes the task. It also bounds backfill. A run that
  has started is never cancelled.
- **The tail of a merged window is dropped.** After a skip, a failure or an outage, the next window is
  merged forward and ends at the schedule's next point after now. If that point lies after NotAfter the
  task completes, and the part of the window before NotAfter is not run. Do not combine NotAfter with
  MaxDrift-based skipping if that loss is not acceptable; use backfill, which is never skipped.
- **MaxRuns** is the lifetime run count, the persisted `Count`, so a restart does not hand a task another
  N runs. Successful and failed runs count (including each backfill retry of the same window, so one bad
  window can use up the budget); runs skipped for drift do not.
- **Registering a completed ID again completes it again**, from the saved state and without a run, for as
  long as the state and the options still reach a limit. The completed callback therefore fires again
  after every restart and must be idempotent. Raising `WithMaxRuns` or `WithNotAfter` on re-registration
  continues the task from its saved state.

### One-time schedules and `ErrNoMoreRuns`

`At(t)` runs a task exactly once, at `t`. Any schedule can end a task by returning `ErrNoMoreRuns` from
`Next`; the scheduler then completes the task as described above, with reason `CompletedScheduleExhausted`,
and logs no error. Any other error from `Next` is logged and leaves the task registered but not scheduled.

- **Window.** [registration time, `t`) without backfill, [`NotBefore`, `t`) with it. A `t` that has already
  passed fires at once and is subject to MaxDrift like any late run: within it the run has an empty window
  [`t`, `t`) (use backfill with `NotBefore` for a real range); beyond it the run is skipped, the skip
  callback is called, and the task completes.
- **Exhausted when covered.** `At(t)` is exhausted once the reference time (the covered-until point or a
  previous window end) is not before `t`. A successful run covers its window, so registering the same task
  again, for example after a restart, completes it again without a run.
- **Failure.** A failed run is recorded but does not cover its window, and a one-time schedule has no next
  window to merge it into, so the task completes without a retry in the process. The window is still
  uncovered, so it runs again after a restart or re-registration. The same holds for a skipped run: set a
  large MaxDrift for "run whenever possible".
- **Later time.** Registering `At(t2)` with `t2` after `t` under the same ID runs the window [`t`, `t2`).

## 9. Running a task now, and pausing it

`Scheduler.RunNow(ctx, id)` starts an invocation of an existing task immediately, outside its schedule. It is a
normal run: it waits in the ready queue like any due run (`WithMaxConcurrentRuns`, priority), uses the task's
retry policy, callbacks, telemetry and state store, and counts in its statistics, run limit and suspension.
`inv.Manual()` is true for it, and so is `InvocationRecord.Manual` (the `manual` column of the SQL log).

- **Window.** `[covered-until, now)`: from the end of the task's last successful window to the time of the
  call. A task that has not been scheduled yet gets an empty window at the time of the call.
- **Success** moves covered-until to the end of that window, so the next scheduled window starts there. A cron
  schedule stays on its grid (the next run is the next matching time). An interval schedule continues from the
  manual run's end: with an interval of 10s, a run now at 27s is followed by a run at 37s with the window
  [27s, 37s). This is the one case where a window end is not a point of the schedule's original sequence.
- **Failure** leaves the window open, like any failed run. The next run covers it too; for an interval schedule
  it ends one interval after the manual run's end, so a manual run at 7s that fails is followed by a run at
  17s with the window [0s, 17s).
- **Rejected** with `ErrRunRejected` when a run of the task is executing or queued, the task is suspended,
  it reached its maximum number of runs, or the time is after its `NotAfter`. `ErrNotRunning` when the
  scheduler is not running, `ErrTaskNotFound` for an unknown ID. A backfilling task is not rejected: its run
  now covers the whole backlog in one window.

`Pause(ctx, id)` and `Resume(ctx, id)` hold a task without deleting its saved state, which `RemoveTask` does.

- A paused task starts no runs and has no timer. A run waiting in the queue is dropped without executing it or
  calling a callback, and its window stays uncovered. A run that is executing finishes and is recorded; the
  task is then not scheduled again. Its status is `StatusPaused` (`StatusRunning` until the run ends).
- Pausing is neither a failure nor a skip, and nothing is skipped while paused.
- **Resume** schedules the task as after downtime (5.3): the windows that passed merge into one run from the
  covered-until point. Within MaxDrift it runs at once; beyond it, the late run is skipped once, with the skip
  callback, and the next run covers the whole gap.
- A pause is not saved. A stop and start of the scheduler and a replacement of the task end it. A paused task
  can still be run now, and stays paused afterwards.

## 10. Observability

| Question | Where to look |
|---|---|
| Was a window skipped? | `outcome = 'skipped'` rows; `crunner.task.skips`; skip callback; warn log "Task run skipped due to excessive drift" for the first skip of a series (later ones log at debug) and info "Task runs again after skips" |
| How long was the task unable to run? | `skipped_at - expected_at` on the skip row, or the next run's window length |
| What did a run cover? | `inv.Window()`, or `window_start`/`window_end` on the record |
| Is a backfill in progress? | Runs whose `window_end` is far before `started_at` (`expected_at` is set to the start time, so it will not show it), many runs per second for one task; info logs "Task backfilling" and "Task caught up" |
| Which attempts made up an invocation? | `invocation_id` and `attempt` on the records; `crunner.invocation.*` span attributes; `crunner.task.retries`; debug log "Task attempt failed; retrying" |
| Is the task late? | `crunner.task.run.drift`. **Does not show backfill lag**: backfilling windows have expected time = now. |

Known gaps (current behaviour, not guarantees):

- There is no metric for how far a backfilling task trails the present, so a backfill that is not converging
  looks healthy on the drift histogram.
- One skip record covers any number of missed grid points; the count is not recorded.
- A downtime skip and an overlap skip share the same `skipped` outcome and cannot be told apart other than
  by the size of `skipped_at - expected_at`.

## 11. Verified timelines

These were run against the scheduler with a fake clock (`testing/synctest`), restarting with a shared store.

Restart (interval 10s, MaxDrift 2s, stopped at 35s, restarted at 95s, then observed to 120s):

```
no backfill:  [0,10) [10,20) [20,30)  |  [30,100) at 100s  [100,110)  [110,120)      skips=1
backfill:     [-30,-20) [-20,-10) [-10,0) at 0s   [0,10) [10,20) [20,30)
              |  [30,40) [40,50) [50,60) [60,70) [70,80) [80,90) all at 95s
              |  [90,100) at 100s  [100,110)  [110,120)                              skips=0
```

Overrun (interval 10s, run takes 15s, MaxDrift 1s, observed 100s):

```
no backfill:  [0,10) at 10s  [10,30) at 30s  [30,50) at 50s  [50,70) at 70s  [70,90) at 90s   skips=4
backfill:     [0,10) at 10s  [10,20) at 25s  [20,30) at 40s  [30,40) at 55s  [40,50) at 70s ... skips=0
```
