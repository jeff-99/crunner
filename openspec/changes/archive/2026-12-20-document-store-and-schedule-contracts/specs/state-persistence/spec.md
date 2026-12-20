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
The scheduler SHALL provide at-least-once execution per window: a window that has not been saved as covered SHALL run again after a restart or a re-registration with the same store. A running scheduler SHALL continue from its own progress when a save fails, so a failed save has no effect until the scheduler is replaced. Because each window starts where the last saved window ended, a window that runs again after a restart MAY overlap a range that already ran. Invocation records MAY be missing after a failed save, and a retried save MAY write a record again.

#### Scenario: A failed save does not change a running scheduler
- **GIVEN** a task whose first run for window [0s, 10s) succeeded but whose state could not be saved
- **WHEN** its next run starts on the same scheduler
- **THEN** its window is [10s, 20s)

#### Scenario: Window repeats after a restart following a failed save
- **GIVEN** a task whose run for window [10s, 20s) succeeded but whose state could not be saved, after a save of covered-until 10s
- **WHEN** a new scheduler with the same store registers the task
- **THEN** its first window starts at 10s and overlaps the window that already ran

#### Scenario: Window repeats after a crash
- **GIVEN** a task that finished a run but whose process ended before the result was saved
- **WHEN** the task is registered again with the same ID and store
- **THEN** it runs again for the window that was not saved as covered
