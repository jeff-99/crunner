## MODIFIED Requirements

### Requirement: Pluggable schedules
The library SHALL accept any schedule that, given a scheduling start time and an optional reference time, returns the next run time or an error. The reference time SHALL be a previous point of the task's window sequence — normally the end of the task's previous trigger window — and never the actual start of a run. It is absent for the first window. A schedule that returns the exported no-more-runs sentinel error SHALL be treated as exhausted, not as failing (see Exhausted schedules).

#### Scenario: Custom schedule
- **WHEN** a task is registered with a user-defined schedule
- **THEN** the scheduler uses that schedule to compute each next run time

#### Scenario: Schedule error
- **WHEN** a schedule returns an error other than the no-more-runs sentinel while computing the next run
- **THEN** the error is logged and the task is not scheduled again

#### Scenario: Reference time is the previous window end
- **WHEN** a custom schedule is asked for the next run of a task whose previous window ended at T and whose run started at T+3s
- **THEN** the reference time passed to the schedule is T

## ADDED Requirements

### Requirement: One-time schedule
The library SHALL provide a one-time schedule that triggers a task exactly once at a given time. It SHALL return that time when asked for a run after no reference time or after a reference time before it, and SHALL report that it has no further runs when the reference time is not before it. A zero time SHALL be rejected at registration.

#### Scenario: Future time
- **WHEN** a task is registered with a one-time schedule for a time 10 seconds in the future
- **THEN** it runs once, 10 seconds later, and never again

#### Scenario: Window of the single run
- **WHEN** a one-time task without backfill runs
- **THEN** its window starts at the registration time and ends at the given time

#### Scenario: Window with backfill
- **WHEN** a one-time task with backfill and NotBefore runs
- **THEN** its window starts at NotBefore and ends at the given time

#### Scenario: Past time within drift
- **WHEN** a task is registered with a one-time schedule for a time 5 seconds in the past and MaxDrift is 30 seconds
- **THEN** it runs immediately, once, with an empty window that starts and ends at the given time

#### Scenario: Past time beyond drift
- **WHEN** a task is registered with a one-time schedule for a time one hour in the past and MaxDrift is 30 seconds
- **THEN** the run is skipped as for any late run, the skip callback is called once, and the task then completes

#### Scenario: Zero time
- **WHEN** a task is registered with a one-time schedule for the zero time
- **THEN** an error matching ErrInvalidSchedule is returned and no task is stored

### Requirement: Exhausted schedules
A schedule SHALL be able to signal that it has no further runs by returning a dedicated, exported sentinel error. The scheduler MUST treat this signal as normal completion, not as a failure.

#### Scenario: Custom schedule ends
- **WHEN** a user-defined schedule returns the no-more-runs sentinel error
- **THEN** no error is logged and the task is not scheduled again

#### Scenario: Other schedule errors unchanged
- **WHEN** a schedule returns any other error
- **THEN** the error is logged and the task is not scheduled again
