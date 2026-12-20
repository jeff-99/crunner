## MODIFIED Requirements

### Requirement: Stopping the scheduler
Stopping a running scheduler SHALL cancel the scheduler context, stop all pending timers, drop every run waiting in the ready queue, and wait for the scheduler's own loop and for running tasks to return until the caller-supplied context is done. Dropped runs SHALL NOT be executed and SHALL NOT invoke any callback, and their windows SHALL remain uncovered. When the loop and all tasks have returned, the scheduler SHALL be idle. If the caller's context ends first, Stop SHALL return an error wrapping the context's error, whatever the scheduler is still waiting for, and the scheduler SHALL become idle only after the remaining work returns. While a stop is draining, Start and further Stop calls SHALL NOT block on it.

#### Scenario: Stop waits for running tasks
- **WHEN** Stop is called while a task is executing
- **THEN** the task's context is cancelled and Stop returns only after the task has returned

#### Scenario: Stop when not running
- **WHEN** Stop is called on an idle scheduler
- **THEN** Stop returns no error

#### Scenario: Restart after stop
- **WHEN** a stopped scheduler is started again
- **THEN** its registered tasks are scheduled again

#### Scenario: Stop bounded by context
- **GIVEN** a running task that ignores context cancellation
- **WHEN** Stop is called with a context that times out after 1 second
- **THEN** Stop returns after about 1 second with an error that matches `context.DeadlineExceeded`

#### Scenario: Stop bounded by context with a blocked schedule
- **GIVEN** a running scheduler whose custom schedule's Next call is blocked and ignores cancellation
- **WHEN** Stop is called with a context that times out after 300 milliseconds
- **THEN** Stop returns after about 300 milliseconds with an error that matches `context.DeadlineExceeded`

#### Scenario: Start while still draining
- **GIVEN** Stop has returned a timeout error and a task is still running
- **WHEN** Start is called
- **THEN** Start returns an error and no tasks are scheduled

#### Scenario: Start and Stop do not block on a draining stop
- **GIVEN** a Stop call is waiting for a blocked schedule
- **WHEN** Start and a second Stop with a short context are called
- **THEN** Start returns an error at once and the second Stop returns when its own context ends

#### Scenario: Timed-out Stop leaves the scheduler stopping
- **GIVEN** Stop has returned a timeout error because a task or a schedule is still running
- **WHEN** nothing new is started, and a second Stop with a longer context is called
- **THEN** the scheduler stays stopping until the remaining work returns, no task is scheduled or started in the meantime, and the second Stop waits for the same drain and returns no error once the scheduler is idle

#### Scenario: Idle after draining
- **GIVEN** Stop has returned a timeout error
- **WHEN** the remaining task finally returns
- **THEN** the scheduler becomes idle and can be started again

#### Scenario: Stop drops queued runs
- **GIVEN** a scheduler with a maximum of 1 concurrent run, a running task and a task with a run waiting in the ready queue that has a skip callback
- **WHEN** Stop is called
- **THEN** the queued run is not executed, none of its callbacks is called, and after the next Start its window is covered by a later run according to the drift rules
