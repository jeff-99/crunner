# Spec Delta

## MODIFIED Requirements

### Requirement: Replacing a task
Registering a task with an ID that is already registered SHALL replace the existing task: its pending timer is stopped, its removed callback is invoked asynchronously, and only the new task is scheduled from then on. Replacement SHALL be atomic: when registrations with the same ID race, exactly one task ends up registered and every other task registered under that ID is displaced and has its removed callback invoked exactly once. Replacement and removal are the only events that invoke a task's removed callback. Replacement SHALL keep the task's saved state in the state store and the new task SHALL continue from it.

#### Scenario: Overwrite with same ID
- **WHEN** a second task is registered under an existing ID
- **THEN** the first task no longer runs, its removed callback is called, and the second task runs on its schedule

#### Scenario: Concurrent registrations with the same ID
- **WHEN** N tasks are registered under the same ID concurrently
- **THEN** exactly one of them remains registered and runs, and the removed callbacks of the other N-1 are each called exactly once

#### Scenario: Overwrite keeps saved state
- **WHEN** a task with saved state is replaced by a registration with the same ID
- **THEN** the saved state is not deleted and the new task continues from it

#### Scenario: Overwrite does not call the skip callback
- **WHEN** a task with a skip callback is replaced
- **THEN** its skip callback is not called

### Requirement: Removing a task
The scheduler SHALL remove a task by ID, using a caller-supplied context: it stops the task's pending timer, invokes its removed callback asynchronously and deletes the task's saved state from the state store. Removal SHALL be atomic: when removals of the same ID race, exactly one succeeds.

#### Scenario: Remove existing task
- **WHEN** a registered task is removed
- **THEN** it no longer runs and its removed callback is called

#### Scenario: Remove unknown task
- **WHEN** RemoveTask is called with an ID that is not registered
- **THEN** an error matching `ErrTaskNotFound` is returned

#### Scenario: Concurrent removals of the same ID
- **WHEN** RemoveTask is called concurrently several times for one registered ID
- **THEN** exactly one call returns no error, the others return an error matching `ErrTaskNotFound`, and the removed callback is called exactly once

#### Scenario: Removal does not call the skip callback
- **WHEN** a task with a skip callback is removed
- **THEN** its skip callback is not called

#### Scenario: Removal deletes saved state
- **WHEN** a task with saved state is removed
- **THEN** its saved state is deleted from the state store
