## MODIFIED Requirements

### Requirement: Failed load
When loading a task's saved state fails, the scheduler SHALL log the error and SHALL NOT schedule the task, and its snapshot SHALL report no next run time. The scheduler SHALL NOT fall back to fresh state. While the scheduler is running and the task stays registered, the scheduler SHALL retry the load with exponential backoff, starting at one second and doubling up to one minute, and SHALL schedule the task from its saved state as soon as a load succeeds. A stop, a removal or a replacement of the task SHALL cancel a pending retry. The load is bounded by the schedule timeout, which a store is expected to respect through its context.

#### Scenario: Load error keeps the task unscheduled
- **WHEN** the store returns an error loading a backfilling task's state
- **THEN** the task does not run, does not backfill from NotBefore, and its snapshot reports no next run time

#### Scenario: Retried at next Start
- **GIVEN** a task whose state failed to load
- **WHEN** the store recovers and the scheduler is stopped and started again
- **THEN** the task's state is loaded and it is scheduled from its saved covered-until point

#### Scenario: Recovered without restart
- **GIVEN** a running scheduler and a task whose state failed to load
- **WHEN** the store recovers
- **THEN** within one minute the task is scheduled from its saved covered-until point without a Start or a registration

#### Scenario: Backoff between attempts
- **GIVEN** a store whose Load fails every time
- **WHEN** a task is registered on a running scheduler and 10 minutes pass
- **THEN** the store receives loads at about 0s, 1s, 3s, 7s, 15s, 31s, 63s, 123s and then once a minute, and the task never runs

#### Scenario: Retry cancelled by removal
- **GIVEN** a task whose state failed to load and whose retry is pending
- **WHEN** the task is removed
- **THEN** no further load is attempted for it

#### Scenario: Retry cancelled by stop
- **GIVEN** a task whose state failed to load and whose retry is pending
- **WHEN** the scheduler is stopped
- **THEN** no further load is attempted until the next Start
