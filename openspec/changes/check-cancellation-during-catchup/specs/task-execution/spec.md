## ADDED Requirements

### Requirement: Catching up ends when the scheduler stops
When the scheduler computes a task's next window by stepping through points of its schedule that are already in the past, as after a skip for drift, a failed window or a restart after downtime, it SHALL stop doing so as soon as the scheduler is stopped. A computation that ends for that reason SHALL NOT be reported as a schedule failure, and the task SHALL be scheduled again by the next start.

#### Scenario: Stop during catch-up
- **GIVEN** a custom schedule that advances one second per call and a task whose catch-up needs millions of calls
- **WHEN** the scheduler is stopped while the catch-up is running
- **THEN** the catch-up ends promptly and Stop returns

#### Scenario: Stop during catch-up is not a failure
- **WHEN** a catch-up is ended by a stop
- **THEN** no error is logged for the task, no schedule failure is recorded in telemetry, and the next start schedules the task

#### Scenario: Catch-up without a stop is unchanged
- **WHEN** a task whose saved state is one hour old on an interval of one second is started
- **THEN** its next window is computed as before and the task runs on its schedule
