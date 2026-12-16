## ADDED Requirements

### Requirement: Completion when the schedule is exhausted
When a task's schedule reports that it has no further runs, the scheduler SHALL complete the task as defined by `add-run-limits`: stop scheduling it, drop it from its registered tasks, keep its saved state and run log, not call its removed callback, and call its completed callback once with the reason schedule exhausted. The task SHALL complete only after its last run has finished or been skipped.

#### Scenario: One-time task completes after its run
- **WHEN** a one-time task has run and has a completed callback
- **THEN** it is no longer listed by ScheduledTasks, its removed callback was not called, the completed callback was called once with reason schedule exhausted, and no Delete call reached the state store

#### Scenario: Skipped one-time task completes
- **WHEN** the run of a one-time task is skipped for drift
- **THEN** the skip callback is called once, the skip is recorded without moving the covered-until point, and the task then completes

#### Scenario: Failed one-time task completes
- **WHEN** the run of a one-time task fails
- **THEN** the error is recorded and the task completes without a second run in the process, and its covered-until point has not moved

#### Scenario: Uncovered window runs again after a restart
- **GIVEN** a one-time task whose run failed and whose covered-until point is before its time
- **WHEN** a new scheduler with that store registers it again
- **THEN** it runs again

#### Scenario: Covered one-time task is not run again
- **GIVEN** a one-time task that ran successfully, so its covered-until point is its time
- **WHEN** a new scheduler with that store registers it again
- **THEN** no run is executed and the task completes

#### Scenario: Same ID with a later time continues
- **GIVEN** the same saved state
- **WHEN** a one-time task with a later time is registered under the same ID
- **THEN** it runs once with a window from the earlier time to the later time

#### Scenario: Task ID reusable after completion
- **WHEN** a one-time task has completed and a new task is registered under the same ID
- **THEN** the new task is scheduled from the saved state, and no removed callback is called for the completed task

#### Scenario: Window never starts after it ends
- **WHEN** a task's first window would start after its end because its schedule returned a time before the registration time
- **THEN** the window starts at its end
