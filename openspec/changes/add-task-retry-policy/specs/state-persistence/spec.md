## MODIFIED Requirements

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
