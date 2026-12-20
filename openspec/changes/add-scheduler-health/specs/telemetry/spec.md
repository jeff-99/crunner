## ADDED Requirements

### Requirement: State store failures are counted
The scheduler SHALL record a counter of failed state store calls, with an operation attribute of `load`, `record` or `delete`, incremented once for each call that returns an error.

#### Scenario: Failed record counted
- **WHEN** the store returns an error from a Record call
- **THEN** the store error counter increases by 1 with operation `record`

#### Scenario: Failed load counted
- **WHEN** the store returns an error from a Load call
- **THEN** the store error counter increases by 1 with operation `load`

#### Scenario: Successful calls not counted
- **WHEN** store calls succeed
- **THEN** the store error counter does not change
