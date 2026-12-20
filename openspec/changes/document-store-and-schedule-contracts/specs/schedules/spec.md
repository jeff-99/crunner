## ADDED Requirements

### Requirement: Schedule implementations
A schedule's Next SHALL be deterministic for the same arguments and free of side effects, because the scheduler calls it repeatedly: for the next window, to catch up after a skip, and to find a retry's deadline. It SHALL return a time after the reference time or an error, SHALL tolerate being called again with the same or later arguments, and SHALL return promptly when its context is cancelled. The scheduler SHALL NOT call Next concurrently for one task, but MAY call it from different goroutines over the task's lifetime.

#### Scenario: Repeated calls give the same result
- **WHEN** a schedule's Next is called twice with the same arguments
- **THEN** both calls return the same time

#### Scenario: Schedule that does not advance
- **WHEN** a schedule returns a time that is not after the reference time while the scheduler is catching up
- **THEN** the scheduler treats it as an error, logs it and does not schedule the task

#### Scenario: Cancelled context
- **WHEN** a schedule's Next receives a context that has been cancelled because the scheduler was stopped
- **THEN** it returns promptly
