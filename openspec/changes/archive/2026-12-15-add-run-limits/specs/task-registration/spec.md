## MODIFIED Requirements

### Requirement: Registration validation
RegisterTask SHALL reject, with a non-nil error and without storing or scheduling anything, a nil task, a nil schedule, an interval schedule with a non-positive interval, a negative MaxDrift, a NotAfter that is not after NotBefore, backfill without NotBefore, a maximum number of runs of zero or less, and a nil callback function. The error SHALL match an exported sentinel error via errors.Is, and all detected problems SHALL be reported together. A rejected registration SHALL leave an existing task with the same ID untouched.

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

#### Scenario: Non-positive max runs
- **WHEN** RegisterTask is called with a maximum of 0 runs
- **THEN** an error matching ErrInvalidOption is returned and no task is stored

#### Scenario: Backfill without start
- **WHEN** RegisterTask is called with backfill enabled and no NotBefore
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Nil callback
- **WHEN** RegisterTask is called with a success, error, skip, removed or completed callback option holding a nil function
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Multiple problems
- **WHEN** RegisterTask is called with a nil task and a negative MaxDrift
- **THEN** the returned error matches both ErrInvalidTask and ErrInvalidOption

#### Scenario: Rejected re-registration keeps the running task
- **WHEN** a task is registered again under the same ID with a maximum of 0 runs
- **THEN** RegisterTask returns an error and the existing task keeps running
