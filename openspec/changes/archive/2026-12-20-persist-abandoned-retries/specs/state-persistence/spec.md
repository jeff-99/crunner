## MODIFIED Requirements

### Requirement: Recording runs and skips
After each attempt of a registered task, after each invocation skipped for drift, and after a retry that was dropped in the ready queue, the scheduler SHALL pass the task's state and a record of that attempt to the store in a single call, so that a store can save both atomically. For an attempt that is retried, the state passed SHALL be unchanged by that attempt: covered-until, counts, run times and last error SHALL only change with an invocation's final outcome. For a retry that was dropped, the state passed SHALL include the invocation's final outcome, the failure of its last executed attempt. Results of tasks that are no longer registered SHALL NOT be recorded.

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

#### Scenario: Dropped retry recorded
- **GIVEN** a scheduler with a maximum of 1 concurrent run, and a task with a count of 4 and a retry policy whose first attempt for window [0s, 10s) failed at 10s
- **WHEN** its retry waits in the ready queue beyond MaxDrift and is dropped
- **THEN** the store receives state with count 5, failed count incremented and the failure's error text, together with an abandoned record for attempt 2 of the same invocation and window

#### Scenario: Dropped retry reaching a run limit
- **GIVEN** a task with a maximum of 1 run whose first attempt failed and whose retry is dropped in the queue
- **WHEN** the task completes
- **THEN** the store holds a count of 1, so that registering the task again after a restart completes it again without running it

### Requirement: Invocation record contents
An invocation record SHALL describe one attempt and SHALL contain the task ID, the task's tags, the invocation ID, the attempt number, the window start and end, the expected trigger time, the outcome (success, error, skipped or abandoned), the error text for errors, the annotations made during the attempt, and the start and finish times of an executed attempt or the time a skip was decided. A skipped invocation SHALL be recorded with attempt number 1. A retry that was dropped before it started SHALL be recorded with the outcome abandoned, the attempt number it would have had, the error text of the failure that became the invocation's final outcome, and neither a start nor a finish time.

#### Scenario: Error record
- **WHEN** a task with tag `tenant_id=t1`, invoked for window [0s, 10s), starts at 10s, annotates `export_id=x-123` and fails at 12s with error "boom"
- **THEN** its invocation record has tag `tenant_id=t1`, a non-empty invocation ID, attempt 1, window [0s, 10s), expected trigger time 10s, outcome error, error text "boom", annotation `export_id=x-123`, start 10s and finish 12s

#### Scenario: Skip record has no annotations
- **WHEN** an invocation is skipped for drift
- **THEN** its invocation record has outcome skipped, attempt 1, the task's tags and no annotations

#### Scenario: Retry record
- **WHEN** a task's first attempt for window [0s, 10s) fails at 12s and its retry starts at 14s and succeeds at 15s
- **THEN** the second record has the same invocation ID and window as the first, attempt 2, expected trigger time 10s, outcome success, start 14s and finish 15s

#### Scenario: Abandoned record
- **WHEN** a task's first attempt for window [0s, 10s) fails with error "boom" and its retry is dropped in the ready queue
- **THEN** a record with the same invocation ID and window, attempt 2, outcome abandoned, error text "boom" and no start or finish time is recorded
