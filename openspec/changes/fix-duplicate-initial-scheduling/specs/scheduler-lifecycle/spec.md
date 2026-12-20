## REMOVED Requirements

### Requirement: Concurrency safety
**Reason**: Replaced by "Safe concurrent use", which keeps the guarantees, adds that a task is scheduled once however Start and registration interleave, and drops the scenario about periodic summaries, which no longer exist. Scenarios cannot be dropped or renamed through a MODIFIED block.
**Migration**: None; the guarantees are unchanged.

## ADDED Requirements

### Requirement: Safe concurrent use
All exported scheduler methods SHALL be safe to call concurrently with each other and with running tasks, including Start and Stop themselves, and the scheduler SHALL NOT perform unsynchronised concurrent access to per-task state such as timers and trigger metadata, or to its own lifecycle state such as the scheduler context. A task SHALL be scheduled exactly once for each start of the scheduler, however Start and the registration of that task interleave, so that no window of a task runs twice at the same time.

#### Scenario: Concurrent register, remove and stop under the race detector
- **WHEN** tasks are registered, replaced and removed from several goroutines while the scheduler is running and tasks are executing, and then Stop is called, with the race detector enabled
- **THEN** no data race is reported and Stop returns after all running tasks have returned

#### Scenario: Task snapshots read while runs complete
- **WHEN** tasks complete runs while other goroutines read task snapshots with Task and ScheduledTasks, with the race detector enabled
- **THEN** no data race is reported and run counts reflect every completed run

#### Scenario: Replaced task's pending timer does not run it
- **WHEN** a task with a pending timer is replaced or removed and its old timer fires afterwards
- **THEN** the old task is not executed

#### Scenario: Concurrent Start, Stop, registration and removal
- **WHEN** Start and Stop are called repeatedly from several goroutines while other goroutines register and remove tasks, with the race detector enabled
- **THEN** no data race is reported, calls that do not apply to the current state return their usual error or no-op, and a final Stop leaves the scheduler idle

#### Scenario: Start racing a registration
- **GIVEN** a task whose registration has stored it but not yet checked whether the scheduler is running
- **WHEN** Start is called and its first run is executing, and the registration then completes
- **THEN** the task is not scheduled a second time, and no window of the task is executed more than once

#### Scenario: Duplicate scheduling request
- **WHEN** the scheduler receives a second scheduling request for a task it already schedules in the current run
- **THEN** the request is ignored and the task keeps a single pending run

#### Scenario: Restart schedules the task again
- **WHEN** a scheduler is stopped and started again
- **THEN** every registered task is scheduled once for the new run
