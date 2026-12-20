## ADDED Requirements

### Requirement: Invocations report manual runs
An invocation SHALL report whether it was started by running the task now rather than by its schedule, to the task and to its callbacks.

#### Scenario: Scheduled run
- **WHEN** a task runs on its schedule
- **THEN** its invocation reports that it is not manual

#### Scenario: Manual run
- **WHEN** a task is run now
- **THEN** its invocation, and the invocation passed to its success and error callbacks, report that it is manual
