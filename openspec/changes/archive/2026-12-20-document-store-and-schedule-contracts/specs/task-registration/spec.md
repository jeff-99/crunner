## ADDED Requirements

### Requirement: Nil options are rejected
RegisterTask SHALL reject a nil scheduling option with an error matching ErrInvalidOption instead of panicking, and SHALL report it together with any other detected problem.

#### Scenario: Nil option
- **WHEN** RegisterTask is called with a nil option among valid ones
- **THEN** an error matching ErrInvalidOption is returned and no task is stored

#### Scenario: Nil option with another problem
- **WHEN** RegisterTask is called with a nil option and a nil task
- **THEN** the returned error matches both ErrInvalidOption and ErrInvalidTask
