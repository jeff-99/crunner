# Spec Delta

## ADDED Requirements

### Requirement: Task priority
A task SHALL have an integer priority set at registration, defaulting to 0, where a higher value means more important. Any integer, including negative values, SHALL be accepted. The priority SHALL only affect the order in which queued runs start (see run-admission), and SHALL have no effect while the scheduler has no concurrent-run limit or has free slots.

#### Scenario: Default priority
- **WHEN** a task is registered without a priority option
- **THEN** its priority is 0

#### Scenario: Negative priority
- **WHEN** a task is registered with priority -5
- **THEN** registration succeeds and the task's queued runs rank below those of priority 0 tasks

#### Scenario: Replacement takes the new priority
- **WHEN** a task registered with priority 1 is replaced by a registration with the same ID and priority 7
- **THEN** the task's priority is 7
