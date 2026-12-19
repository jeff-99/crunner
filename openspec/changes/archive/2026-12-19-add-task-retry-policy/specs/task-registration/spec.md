## MODIFIED Requirements

### Requirement: Registration validation
RegisterTask SHALL reject, with a non-nil error and without storing or scheduling anything, a nil task, a nil schedule, an interval schedule with a non-positive interval, a cron schedule that was not built by the cron constructor, a negative MaxDrift, a NotAfter that is not after NotBefore, backfill without NotBefore, a maximum number of runs of zero or less, a nil callback function, and an invalid retry policy. A retry policy SHALL be invalid when its maximum number of retries is less than 1, its initial delay is not greater than 0, its multiplier is negative or greater than 0 and less than 1, its maximum delay is negative, or its initial delay is not less than the task's MaxDrift. A problem with a single scheduling option SHALL be detected by that option when RegisterTask applies it. The error SHALL match an exported sentinel error via errors.Is, and all detected problems, from options and from checks that combine options or concern the schedule, SHALL be reported together. A rejected registration SHALL leave an existing task with the same ID untouched.

#### Scenario: Nil task
- **WHEN** RegisterTask is called with a nil task
- **THEN** an error matching ErrInvalidTask is returned and no task is stored

#### Scenario: Nil schedule
- **WHEN** RegisterTask is called with a nil schedule
- **THEN** an error matching ErrInvalidSchedule is returned and no task is stored

#### Scenario: Zero interval
- **WHEN** RegisterTask is called with an interval schedule of 0
- **THEN** an error matching ErrInvalidSchedule is returned

#### Scenario: Zero cron schedule
- **WHEN** RegisterTask is called with a zero-value cron schedule, such as a struct literal with only the expression set
- **THEN** an error matching ErrInvalidSchedule is returned and no task is stored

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

#### Scenario: Omitted callback
- **WHEN** RegisterTask is called without any callback option
- **THEN** registration succeeds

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

#### Scenario: Several invalid options
- **WHEN** RegisterTask is called with a nil success callback and a maximum of 0 runs
- **THEN** the returned error matches ErrInvalidOption and describes both problems

#### Scenario: Rejected re-registration keeps the running task
- **WHEN** a task is registered again under the same ID with a maximum of 0 runs
- **THEN** RegisterTask returns an error and the existing task keeps running
