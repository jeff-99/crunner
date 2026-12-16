## ADDED Requirements

### Requirement: NotAfter limit
The scheduler SHALL NOT execute a run whose trigger window ends after the task's NotAfter time. When the next window would end after NotAfter, the task SHALL complete. A window is a single window or a merged one (after a drift skip, a failed run or a long outage); a merged window that ends after NotAfter SHALL NOT be executed, and the part of it before NotAfter SHALL NOT be run separately.

#### Scenario: Interval task stops at NotAfter
- **WHEN** a 10-second interval task is registered with NotAfter 35 seconds after registration
- **THEN** it runs for the windows ending at 10, 20 and 30 seconds and then completes

#### Scenario: Window ending exactly at NotAfter
- **WHEN** a task's next window ends exactly at NotAfter
- **THEN** that run is executed

#### Scenario: Backfill bounded by NotAfter
- **WHEN** a task with backfill has NotBefore and NotAfter both in the past
- **THEN** it backfills only the windows ending at or before NotAfter and then completes

#### Scenario: Merged window straddling NotAfter
- **WHEN** a 10-second interval task with NotAfter at 50 seconds is skipped for drift on window [30s, 40s) and its next window would be [30s, 70s)
- **THEN** that window is not executed and the task completes

### Requirement: Maximum number of runs
The scheduler SHALL complete a task when its run count reaches the configured maximum number of runs. The run count SHALL be the task's persisted count, so the limit holds across restarts and re-registrations. Successful and failed runs SHALL count; runs skipped for excessive drift SHALL NOT count.

#### Scenario: Limited runs
- **WHEN** an interval task is registered with a maximum of 3 runs
- **THEN** it runs exactly 3 times and then completes

#### Scenario: Skipped runs not counted
- **WHEN** a task with a maximum of 2 runs has one run skipped for drift
- **THEN** it still executes 2 runs before completing

#### Scenario: Failed runs counted
- **WHEN** a task with a maximum of 2 runs has its first run fail
- **THEN** it executes one more run and then completes

#### Scenario: Limit holds across a restart
- **GIVEN** a task with a maximum of 3 runs whose saved state has a count of 2
- **WHEN** a new scheduler with that store registers it and starts
- **THEN** it executes exactly 1 more run and then completes

### Requirement: Completion of limited tasks
When a task completes because of NotAfter or its maximum number of runs, the scheduler SHALL stop scheduling it and drop it from its registered tasks and its memory. Completion SHALL NOT delete the task's saved state or its run log, and SHALL NOT call the removed callback; only RemoveTask deletes saved state. A task registered under the ID of a task that has completed SHALL complete again, without executing a run, for as long as its saved state and options still reach a limit. Raising the limit on re-registration SHALL let the task continue from its saved state.

#### Scenario: Completed task unregistered
- **WHEN** a task reaches its maximum number of runs
- **THEN** it is no longer listed by ScheduledTasks and its removed callback was not called

#### Scenario: History is kept
- **WHEN** a task completes because of its limit
- **THEN** the state store receives no Delete call for it, and its saved state still holds the final count and covered-until point

#### Scenario: RemoveTask still deletes
- **WHEN** RemoveTask is called for a registered task that has not completed
- **THEN** its saved state is deleted as before

#### Scenario: Completed task is not run again after a restart
- **GIVEN** a task with a maximum of 3 runs whose saved state has a count of 3
- **WHEN** a new scheduler with that store registers it and starts
- **THEN** no run is executed and the task completes

#### Scenario: Raising the limit continues the task
- **GIVEN** the same saved state
- **WHEN** the task is registered with a maximum of 5 runs
- **THEN** it executes 2 more runs from its saved covered-until point and then completes

#### Scenario: Replacement while completing
- **WHEN** a task completes at the same moment a task with the same ID is registered
- **THEN** the replacement stays registered

### Requirement: Completed callback
A task MAY have a completed callback. The scheduler SHALL call it once each time it completes the task, with a snapshot of the task and the reason, the maximum number of runs or NotAfter. The callback SHALL be invoked asynchronously so that it never blocks scheduling, and Stop SHALL wait for it. It SHALL NOT be called for a task that is removed or replaced, and the removed callback SHALL NOT be called for a completed task.

#### Scenario: Completed callback after the last run
- **WHEN** a task with a maximum of 3 runs and a completed callback finishes its third run
- **THEN** the callback is called once with reason maximum number of runs and a snapshot with count 3

#### Scenario: Completed callback at NotAfter
- **WHEN** a task with NotAfter completes because its next window would end after NotAfter
- **THEN** the callback is called once with reason NotAfter

#### Scenario: Completed callback again after a restart
- **WHEN** a completed task is registered again on a new scheduler with the same store
- **THEN** the callback is called again when the task completes from its saved state

#### Scenario: Blocking completed callback
- **WHEN** a completed callback blocks indefinitely
- **THEN** other tasks keep running on their schedules

#### Scenario: Stop waits for the completed callback
- **WHEN** Stop is called while a completed callback is running
- **THEN** Stop returns only after that callback has returned
