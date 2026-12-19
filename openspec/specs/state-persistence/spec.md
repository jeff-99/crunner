# state-persistence Specification

## Purpose
Lets a scheduler persist each task's progress in a pluggable store, so that tasks resume from their last successful window after a process restart or a re-registration, and gives callers a hook for a log of runs.

## Requirements

### Requirement: State store
A scheduler SHALL use a state store. By default it SHALL use an in-memory store that keeps only each task's latest saved state and no run log. A caller MAY supply another store at construction; supplying nil SHALL keep the default.

#### Scenario: Default store
- **WHEN** a scheduler is created without a state store and a task runs
- **THEN** the task's progress is saved in memory and no run log is kept

### Requirement: Saved task state
A task's saved state SHALL contain its covered-until point (the start of its next window), its tags, its run, success and error counts, its last run, last successful run and last errored run times, and the text of its last error. State SHALL be keyed by task ID.

#### Scenario: State after a failure
- **WHEN** an interval task of 10 seconds with tag `tenant_id=t1` succeeds for window [0s, 10s) and fails for window [10s, 20s)
- **THEN** its saved state has covered-until 10s, tag `tenant_id=t1`, count 2, success count 1, error count 1, and the failure's error text

### Requirement: Restoring state on first schedule
When a task is first scheduled — at registration on a running scheduler, or at Start for a task that has not been scheduled before in this process — the scheduler SHALL load its saved state before computing its first window. Restored counts, run times and last error SHALL be visible in the task's snapshot from then on. A task that was already scheduled in this process SHALL continue from memory when the scheduler is stopped and started again.

#### Scenario: Resume after a process restart
- **GIVEN** a store holding state for task "import" with covered-until T
- **WHEN** a new scheduler with that store registers "import" and starts
- **THEN** the task's first window starts at T and its snapshot shows the saved counts

#### Scenario: Not loaded before first schedule
- **WHEN** a task with saved state is registered on an idle scheduler and inspected before Start
- **THEN** its snapshot reports zero counts

#### Scenario: Stop and Start in the same process
- **WHEN** a scheduler is stopped and started again in the same process
- **THEN** its tasks continue from where they were, without losing progress

### Requirement: Resume from the last successful window
After a restore, a task's first window SHALL start at the saved covered-until point, which is the end of its last successful window, so a window whose run failed or was cut off is covered again. Normal drift rules apply to that first window: when it is late by no more than MaxDrift it runs at once with its original bounds, otherwise it is skipped for drift and merged forward.

#### Scenario: Failed caught-up window runs again after a quick restart
- **GIVEN** an interval task of 10 seconds with the default MaxDrift whose run for window [10s, 20s) failed just before its process exited
- **WHEN** it is registered on a new scheduler with that store, which starts at 25s
- **THEN** its first run has window [10s, 20s) and starts immediately, 5 seconds late

#### Scenario: Failed caught-up window after a long downtime
- **GIVEN** the same task
- **WHEN** the new scheduler starts at 83s
- **THEN** the run for window [10s, 20s) is skipped for drift and the next run has window [10s, 90s)

### Requirement: Backfill resumes from saved state
Saved state SHALL take precedence over NotBefore. A backfilling task with saved state SHALL continue backfilling from its covered-until point.

#### Scenario: Halfway backfill resumes
- **GIVEN** a backfilling interval task of 10 seconds with NotBefore 1000 seconds in the past, whose saved covered-until is 500 seconds in the past
- **WHEN** it is registered on a new scheduler with that store and the scheduler starts
- **THEN** its first run covers the window starting 500 seconds in the past and backfilling continues from there, not from NotBefore

#### Scenario: Failed backfill window runs again
- **GIVEN** a backfilling task whose run for window [-80s, -70s) failed and whose process then exited
- **WHEN** it is registered on a new scheduler with that store and the scheduler starts
- **THEN** its first run has window [-80s, -70s)

### Requirement: Failed load
When loading a task's saved state fails, the scheduler SHALL log the error and SHALL NOT schedule the task, and its snapshot SHALL report no next run time. The scheduler SHALL NOT fall back to fresh state. The load SHALL be retried the next time the scheduler is started. The load is bounded by the schedule timeout, which a store is expected to respect through its context.

#### Scenario: Load error keeps the task unscheduled
- **WHEN** the store returns an error loading a backfilling task's state
- **THEN** the task does not run, does not backfill from NotBefore, and its snapshot reports no next run time

#### Scenario: Retried at next Start
- **GIVEN** a task whose state failed to load
- **WHEN** the store recovers and the scheduler is stopped and started again
- **THEN** the task's state is loaded and it is scheduled from its saved covered-until point

### Requirement: Recording runs and skips
After each attempt of a registered task, and after each invocation skipped for drift, the scheduler SHALL pass the task's state and a record of that attempt to the store in a single call, so that a store can save both atomically. For an attempt that is retried, the state passed SHALL be unchanged by that attempt: covered-until, counts, run times and last error SHALL only change with an invocation's final outcome. Results of tasks that are no longer registered SHALL NOT be recorded.

#### Scenario: Successful run recorded
- **WHEN** a task's run for window [0s, 10s) succeeds
- **THEN** the store receives state with covered-until 10s and a success record for window [0s, 10s)

#### Scenario: Skip recorded
- **WHEN** a task's run for window [10s, 20s) is skipped for drift at 27s
- **THEN** the store receives the task's unchanged covered-until point and a skipped record for window [10s, 20s) decided at 27s

#### Scenario: Removed task not recorded
- **WHEN** a task is removed while its run executes and the run then finishes
- **THEN** no state or record is passed to the store for that run

#### Scenario: Every attempt recorded
- **WHEN** a task with count 4 and a retry policy fails its first attempt for window [0s, 10s) and succeeds on its second
- **THEN** the store first receives state with count 4 and unchanged covered-until together with a failed record for attempt 1, and then state with count 5 and covered-until 10s together with a success record for attempt 2, both records with the same invocation ID

### Requirement: Invocation record contents
An invocation record SHALL describe one attempt and SHALL contain the task ID, the task's tags, the invocation ID, the attempt number, the window start and end, the expected trigger time, the outcome (success, error or skipped), the error text for errors, the annotations made during the attempt, and the start and finish times of an executed attempt or the time a skip was decided. A skipped invocation SHALL be recorded with attempt number 1.

#### Scenario: Error record
- **WHEN** a task with tag `tenant_id=t1`, invoked for window [0s, 10s), starts at 10s, annotates `export_id=x-123` and fails at 12s with error "boom"
- **THEN** its invocation record has tag `tenant_id=t1`, a non-empty invocation ID, attempt 1, window [0s, 10s), expected trigger time 10s, outcome error, error text "boom", annotation `export_id=x-123`, start 10s and finish 12s

#### Scenario: Skip record has no annotations
- **WHEN** an invocation is skipped for drift
- **THEN** its invocation record has outcome skipped, attempt 1, the task's tags and no annotations

#### Scenario: Retry record
- **WHEN** a task's first attempt for window [0s, 10s) fails at 12s and its retry starts at 14s and succeeds at 15s
- **THEN** the second record has the same invocation ID and window as the first, attempt 2, expected trigger time 10s, outcome success, start 14s and finish 15s

### Requirement: Failed save
When the store fails to record a run or skip, the scheduler SHALL log the error and keep scheduling the task from its in-memory state.

#### Scenario: Save error does not stop the task
- **WHEN** the store returns an error recording a successful run
- **THEN** the error is logged and the task's next window starts at the end of the successful window

### Requirement: Removal deletes saved state
Removing a task SHALL unregister it and then delete its saved state from the store, using the caller's context. When the deletion fails, RemoveTask SHALL return an error wrapping the store's error, and the task SHALL remain removed. A run of the task that finishes at the moment of removal MAY write its state back to the store.

#### Scenario: Removed task starts fresh
- **WHEN** a task with saved state is removed and later registered again under the same ID
- **THEN** it starts without saved state, at NotBefore when backfilling or otherwise at the time it is scheduled

#### Scenario: Removal while idle
- **WHEN** a task is removed while the scheduler is not running
- **THEN** its saved state is deleted

#### Scenario: Delete failure
- **WHEN** a task is removed and the store fails to delete its state
- **THEN** RemoveTask returns an error wrapping the store's error, and the task is no longer registered and its removed callback is called

### Requirement: Replacement continues from saved state
Replacing a task by registering another task under the same ID SHALL NOT delete its saved state. The replacement SHALL be scheduled as a new registration and so SHALL load that state when it is first scheduled, continuing from the replaced task's last recorded progress with its counts restored. A run of the replaced task that was still in flight SHALL be dropped and its window run again.

#### Scenario: Redeploy continues a backfill
- **GIVEN** a backfilling task with saved covered-until 500 seconds in the past
- **WHEN** it is replaced by a task with new code under the same ID
- **THEN** the replacement's first window starts 500 seconds in the past

#### Scenario: Replacement while running
- **WHEN** an interval task of 10 seconds has run successfully for windows [0s, 10s) and [10s, 20s), and is replaced at 25s by a task with the same ID and schedule
- **THEN** the replacement's first run has window [20s, 30s) and its snapshot reports count 2
