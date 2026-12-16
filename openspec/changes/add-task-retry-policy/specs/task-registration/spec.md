## MODIFIED Requirements

### Requirement: Registration validation
RegisterTask SHALL reject, with a non-nil error and without storing or scheduling anything, a nil task, a nil schedule, an interval schedule with a non-positive interval, a negative MaxDrift, a NotAfter that is not after NotBefore, backfill without NotBefore, a nil callback function, and an invalid retry policy. A retry policy SHALL be invalid when its maximum number of retries is less than 1, its initial delay is not greater than 0, its multiplier is negative or greater than 0 and less than 1, its maximum delay is negative, or its initial delay is not less than the task's MaxDrift. The error SHALL match an exported sentinel error via errors.Is, and all detected problems SHALL be reported together.

#### Scenario: Nil task
- **WHEN** RegisterTask is called with a nil task
- **THEN** an error matching ErrInvalidTask is returned and no task is stored

#### Scenario: Nil schedule
- **WHEN** RegisterTask is called with a nil schedule
- **THEN** an error matching ErrInvalidSchedule is returned and no task is stored

#### Scenario: Zero interval
- **WHEN** RegisterTask is called with an interval schedule of 0
- **THEN** an error matching ErrInvalidSchedule is returned

#### Scenario: Negative drift
- **WHEN** RegisterTask is called with a negative MaxDrift
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Inverted time range
- **WHEN** RegisterTask is called with NotAfter equal to or before NotBefore
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Backfill without start
- **WHEN** RegisterTask is called with backfill enabled and no NotBefore
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Nil callback
- **WHEN** RegisterTask is called with a success, error, skip or removed callback option holding a nil function
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Retry delay does not fit MaxDrift
- **WHEN** RegisterTask is called with MaxDrift 30 seconds and a retry policy with initial delay 30 seconds
- **THEN** an error matching ErrInvalidOption is returned and no task is stored

#### Scenario: Retry delay fits MaxDrift
- **WHEN** RegisterTask is called with MaxDrift 30 seconds and a retry policy with 3 retries and initial delay 29 seconds
- **THEN** registration succeeds

#### Scenario: Invalid retry policy fields
- **WHEN** RegisterTask is called with a retry policy with 0 retries, with an initial delay of 0, with a multiplier of 0.5, or with a negative maximum delay
- **THEN** each registration returns an error matching ErrInvalidOption

#### Scenario: Multiple problems
- **WHEN** RegisterTask is called with a nil task and a negative MaxDrift
- **THEN** the returned error matches both ErrInvalidTask and ErrInvalidOption
