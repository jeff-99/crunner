# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: Run record contents`
- TO: `### Requirement: Invocation record contents`

## MODIFIED Requirements

### Requirement: Saved task state
A task's saved state SHALL contain its covered-until point (the start of its next window), its tags, its run, success and error counts, its last run, last successful run and last errored run times, and the text of its last error. State SHALL be keyed by task ID.

#### Scenario: State after a failure
- **WHEN** an interval task of 10 seconds with tag `tenant_id=t1` succeeds for window [0s, 10s) and fails for window [10s, 20s)
- **THEN** its saved state has covered-until 10s, tag `tenant_id=t1`, count 2, success count 1, error count 1, and the failure's error text

### Requirement: Invocation record contents
An invocation record SHALL contain the task ID, the task's tags, the window start and end, the expected trigger time, the outcome (success, error or skipped), the error text for errors, the annotations made during the invocation, and the start and finish times of an executed invocation or the time a skip was decided.

#### Scenario: Error record
- **WHEN** a task with tag `tenant_id=t1`, invoked for window [0s, 10s), starts at 10s, annotates `export_id=x-123` and fails at 12s with error "boom"
- **THEN** its invocation record has tag `tenant_id=t1`, window [0s, 10s), expected trigger time 10s, outcome error, error text "boom", annotation `export_id=x-123`, start 10s and finish 12s

#### Scenario: Skip record has no annotations
- **WHEN** an invocation is skipped for drift
- **THEN** its invocation record has outcome skipped, the task's tags and no annotations
