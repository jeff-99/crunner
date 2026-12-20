## MODIFIED Requirements

### Requirement: Removal deletes saved state
Removing a task SHALL unregister it and then delete its saved state from the store, using the caller's context. When the deletion fails, RemoveTask SHALL return an error wrapping the store's error, and the task SHALL remain removed. After a task has been unregistered, no state or record of that task SHALL be written to the store, including the result of a run that was executing when the task was removed, so that the deletion is not undone.

#### Scenario: Removed task starts fresh
- **WHEN** a task with saved state is removed and later registered again under the same ID
- **THEN** it starts without saved state, at NotBefore when backfilling or otherwise at the time it is scheduled

#### Scenario: Removal while idle
- **WHEN** a task is removed while the scheduler is not running
- **THEN** its saved state is deleted

#### Scenario: Delete failure
- **WHEN** a task is removed and the store fails to delete its state
- **THEN** RemoveTask returns an error wrapping the store's error, and the task is no longer registered and its removed callback is called

#### Scenario: Run finishing during removal
- **GIVEN** a task whose run is executing
- **WHEN** the task is removed and the run then finishes
- **THEN** no state or record for that run reaches the store, and the store holds no state for the task

#### Scenario: Write racing a removal
- **GIVEN** a store whose Record call blocks after the scheduler has decided to write a task's result
- **WHEN** RemoveTask is called for that task and the blocked write is then released
- **THEN** after RemoveTask returns the store holds no state for the task
