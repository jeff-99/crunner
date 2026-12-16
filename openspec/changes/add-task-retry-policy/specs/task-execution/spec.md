## MODIFIED Requirements

### Requirement: Callbacks
The scheduler SHALL call the task's success callback after an invocation whose final attempt returns nil, and its error callback with the error after an invocation whose final attempt returns an error or panics. Callbacks SHALL be invoked once per invocation, at its final outcome, and SHALL NOT be invoked for attempts that are retried (see task-retries). A panicking run SHALL be treated as an errored run whose error is a panic error carrying the panic value and stack trace. It SHALL call the task's skip callback when a run is skipped for drift (see Drift skipping), and the task's removed callback only when the task is removed or replaced.

#### Scenario: Error callback
- **WHEN** a task returns an error
- **THEN** the error callback is called with that error and the error count is incremented

#### Scenario: Success callback
- **WHEN** a task returns nil
- **THEN** the success callback is called and the success count is incremented

#### Scenario: Panic reported as error
- **WHEN** a task panics with value `"boom"`
- **THEN** the error callback is called with a panic error whose value is `"boom"` and which includes a stack trace, the error count is incremented, and the success callback is not called

#### Scenario: Retried attempts do not call back
- **WHEN** a task with a retry policy fails its first two attempts for a window and succeeds on the third
- **THEN** the error callback is not called, the success callback is called once, the success count is incremented by 1 and the error count is unchanged

#### Scenario: Error callback after the last attempt
- **WHEN** a task with a policy of 2 retries fails all three attempts for a window
- **THEN** the error callback is called once, with the error of the third attempt, and the error count is incremented by 1

### Requirement: Failed runs leave their window open
An invocation whose final attempt returns an error, panics or is cancelled SHALL NOT mark its window as covered. For a task that is not backfilling, the next window SHALL start at the failed window's start and end at the first point of the schedule's sequence after the time the final failure was handled, so the failed span is merged into the next run as for a drift skip, but without invoking the skip callback. An attempt that is retried SHALL NOT merge its window; its retry runs the same window. Run counts, the last error and the callbacks SHALL be updated as for any errored run.

#### Scenario: Failed window merged into the next
- **WHEN** an interval task of 10 seconds fails its run for window [10s, 20s) at 20s
- **THEN** its next run has window [10s, 30s) and is triggered at 30s

#### Scenario: Window grows while runs keep failing
- **WHEN** the same task also fails its runs for windows [10s, 30s) and [10s, 40s), each at the end of its window
- **THEN** its next run has window [10s, 50s)

#### Scenario: Success closes the window
- **WHEN** the run for window [10s, 50s) succeeds
- **THEN** the next run has window [50s, 60s)

#### Scenario: Long failing run
- **WHEN** the run for window [10s, 20s) starts at 20s and fails at 45s
- **THEN** its next run has window [10s, 50s) and is triggered at 50s, on time

#### Scenario: Panicking run
- **WHEN** an interval task of 10 seconds panics in its run for window [10s, 20s) at 20s
- **THEN** its next run has window [10s, 30s)

#### Scenario: First run fails
- **WHEN** an interval task of 10 seconds is registered at 0s on a running scheduler and its first run, for window [0s, 10s), fails at 10s
- **THEN** its next run has window [0s, 20s)

#### Scenario: Failure does not call the skip callback
- **WHEN** a task with a skip callback fails a run
- **THEN** the skip callback is not called and the task's queue priority boost is unchanged

#### Scenario: Failure followed by drift
- **WHEN** an interval task of 10 seconds with MaxDrift 5 seconds fails its run for window [10s, 20s) at 20s and its next run, for window [10s, 30s), is skipped for drift at 37s
- **THEN** the next run has window [10s, 40s)

#### Scenario: Run cut off by Stop is covered again after Start
- **WHEN** a run for window [10s, 20s) with MaxDrift 30 seconds is still executing when Stop is called, returns the context error, and the scheduler is started again at 25s
- **THEN** the task's next window is [10s, 20s) and, being 5 seconds late within MaxDrift, it runs immediately

#### Scenario: Merge after the last retry
- **WHEN** an interval task of 10 seconds with MaxDrift 30 seconds and a policy of 1 retry with initial delay 3 seconds fails its attempts for window [10s, 20s) at 20s and at 23s
- **THEN** its next invocation has window [10s, 30s) and is triggered at 30s

### Requirement: Failed backfill windows are retried
When an invocation of a backfilling task finally fails, the task SHALL run the same window again, with the same start and end, as a new invocation. The new invocation SHALL become due 500 milliseconds after the final attempt returned and SHALL start as soon as the scheduler can run it. This SHALL continue until the window succeeds, after which backfilling continues with the next window. This delay is fixed and not configurable; a task's retry policy applies within each invocation (see task-retries).

#### Scenario: Backfill run fails
- **WHEN** a backfilling interval task of 10 seconds with NotBefore 100 seconds in the past and no retry policy fails its run for window [-80s, -70s)
- **THEN** 500 milliseconds later it runs window [-80s, -70s) again as a new invocation

#### Scenario: Backfill continues after a successful retry
- **WHEN** the re-run for window [-80s, -70s) succeeds
- **THEN** the task immediately runs window [-70s, -60s) and keeps backfilling

#### Scenario: Retries are not skipped for drift
- **WHEN** a backfilling task with MaxDrift 1 second and no retry policy fails the same window five times
- **THEN** each re-run runs, about 500 milliseconds apart, and the skip callback is not called
