# task-suspension Specification

## Purpose
Stops scheduling a task that keeps failing, reports it through a scheduler callback, and lets the task be resumed by registering it again.

## Requirements

### Requirement: Consecutive failure limit
A scheduler SHALL suspend a task after a maximum number of consecutive failed invocations, 10 by default, configured once for the scheduler. A value of 0 SHALL mean tasks are never suspended, and a negative value SHALL be treated as 0. An invocation whose final attempt returns an error, panics or is cancelled SHALL count as one failure, however many attempts it had; attempts that are retried SHALL NOT count. A successful invocation SHALL reset the task's count to 0. An invocation skipped for drift SHALL neither count nor reset it.

#### Scenario: Success resets the count
- **WHEN** a task on a scheduler with the default limit fails 9 times in a row, then succeeds, then fails 9 times again
- **THEN** it is not suspended

#### Scenario: Skips do not count
- **WHEN** a task on a scheduler with limit 3 fails twice, is skipped for drift twice, and fails once more
- **THEN** it is suspended after that third failure

#### Scenario: Limit 0 never suspends
- **WHEN** a task on a scheduler with limit 0 fails 100 times in a row
- **THEN** it is not suspended and keeps being scheduled

#### Scenario: Retried attempts do not count
- **WHEN** a task on a scheduler with limit 2 and a policy of 3 retries fails all four attempts of one invocation
- **THEN** it is not suspended and its consecutive failure count is 1

#### Scenario: Success on a retry resets the count
- **WHEN** a task on a scheduler with limit 3 has failed two invocations, and its third invocation fails its first attempt and succeeds on the retry
- **THEN** it is not suspended and its consecutive failure count is 0

#### Scenario: Stuck backfill with retries
- **WHEN** a backfilling task on a scheduler with limit 2 and a policy of 1 retry keeps failing the same window
- **THEN** it is suspended after its second failed invocation, which is its fourth failed attempt

### Requirement: Suspending a task
When a task's consecutive failure count reaches its limit, the scheduler SHALL suspend it: the task SHALL stay registered with its windows, counts and last error, and SHALL NOT be scheduled again, including after Stop and Start of the same scheduler, until it is registered again. Removing a suspended task SHALL behave like removing any other task.

#### Scenario: Caught-up task suspended
- **WHEN** an interval task of 10 seconds on a scheduler with limit 3 fails its runs for windows [0s, 10s), [0s, 20s) and [0s, 30s)
- **THEN** it is not run again, and its snapshot reports error count 3, the last error, and no next run time

#### Scenario: Stuck backfill suspended
- **WHEN** a backfilling task on a scheduler with the default limit keeps failing the same window
- **THEN** it is suspended after its 10th failure, about 4.5 seconds after the first

#### Scenario: Suspended across Stop and Start
- **WHEN** a scheduler with a suspended task is stopped and started again
- **THEN** the suspended task is not scheduled

#### Scenario: Removing a suspended task
- **WHEN** a suspended task is removed
- **THEN** it is no longer registered and its removed callback is called

### Requirement: Suspend callback
A scheduler SHALL accept an optional suspend callback at construction. When a task is suspended, the scheduler SHALL call it exactly once for that suspension, asynchronously, with the task ID, the trigger metadata of the run that failed last and that run's error. A blocking callback SHALL NOT block scheduling, and Stop SHALL wait for running suspend callbacks. The task's own skip and removed callbacks SHALL NOT be called because of a suspension.

#### Scenario: Callback receives the failure
- **WHEN** a task on a scheduler with limit 1 fails its run for window [0s, 10s) with error "boom"
- **THEN** the suspend callback is called once with the task's ID, metadata for window [0s, 10s), and error "boom"

#### Scenario: Blocking callback
- **WHEN** the suspend callback blocks indefinitely
- **THEN** other tasks keep running on their schedules

#### Scenario: Stop waits for the callback
- **WHEN** Stop is called while the suspend callback runs
- **THEN** Stop returns only after the callback has returned

### Requirement: Suspended tasks in snapshots
A task snapshot SHALL report whether the task is suspended. A suspended task SHALL report no next run time and no queued or running run.

#### Scenario: Snapshot of a suspended task
- **WHEN** a suspended task is inspected
- **THEN** its snapshot reports suspended, no next run time, and its counts and last error

### Requirement: Resuming by registration
Registering a task under the ID of a suspended task SHALL replace it with a new registration that is not suspended and has a consecutive failure count of 0. The new registration SHALL take its first window from the state store's saved progress, so its first window covers the span that failed.

#### Scenario: Resume a suspended backfill
- **GIVEN** a backfilling task suspended after repeatedly failing window [-80s, -70s)
- **WHEN** a task is registered under the same ID on the running scheduler
- **THEN** it runs window [-80s, -70s) immediately and, on success, continues backfilling

#### Scenario: Resume a suspended caught-up task
- **GIVEN** an interval task of 10 seconds with the default MaxDrift of 30 seconds, suspended after failing windows up to [0s, 30s) without any success
- **WHEN** it is registered again under the same ID at 25s
- **THEN** its first run has window [0s, 10s) and runs immediately, 15 seconds late

### Requirement: Suspension is not persisted
A task's suspension and its consecutive failure count SHALL NOT be saved in the state store. A task registered on a new scheduler SHALL NOT be suspended and SHALL start with a consecutive failure count of 0, whatever its saved state says.

#### Scenario: Restart resumes a suspended task
- **GIVEN** a task that was suspended before its process exited
- **WHEN** it is registered on a new scheduler with the same store and the scheduler starts
- **THEN** it is scheduled from its saved covered-until point
