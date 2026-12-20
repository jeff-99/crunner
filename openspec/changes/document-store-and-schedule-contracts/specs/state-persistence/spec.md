## ADDED Requirements

### Requirement: Store calls may be concurrent
The scheduler SHALL call a state store from more than one goroutine: loading and recording from its main loop and deleting from the goroutine that calls RemoveTask. A state store SHALL be safe for concurrent use, SHALL honour the context it is given, and SHALL return promptly when that context ends. The default in-memory store SHALL be safe for concurrent use.

#### Scenario: Delete concurrent with Record
- **WHEN** a task is removed while another task's result is being recorded, with the race detector enabled
- **THEN** no data race is reported in the in-memory store

#### Scenario: Store honours cancellation
- **WHEN** a store call does not return before its context ends
- **THEN** the scheduler treats the call as failed when the store returns the context's error, and does not wait beyond the context for a store that respects it

### Requirement: Delivery guarantee
The scheduler SHALL provide at-least-once execution per window: a window that has not been saved as covered SHALL run again after a restart, a re-registration or a failed save. Because each window starts where the last saved window ended, a window that runs again after a failed save MAY overlap a range that already ran. Invocation records MAY be missing after a failed save, and a retried save MAY write a record again.

#### Scenario: Window repeats after a failed save
- **GIVEN** a task whose first run for window [0s, 10s) succeeded but whose state could not be saved
- **WHEN** its next run starts
- **THEN** its window starts at 0s and overlaps the window that already ran

#### Scenario: Window repeats after a crash
- **GIVEN** a task that finished a run but whose process ended before the result was saved
- **WHEN** the task is registered again with the same ID and store
- **THEN** it runs again for the window that was not saved as covered
