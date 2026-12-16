# Spec Delta

## MODIFIED Requirements

### Requirement: Trigger windows
The windows of a task SHALL be contiguous and non-overlapping: each window SHALL start exactly at the end of the task's previous successful window, and its end SHALL be a point of the schedule's sequence computed from the previous window's end, independent of when runs actually started or finished. The first window SHALL start when the task is first scheduled — at registration on a running scheduler, at Start for a task registered while the scheduler was idle — or at NotBefore when backfilling. A window normally spans one step of the schedule; after a run is skipped for drift or a caught-up task's run fails, the next window spans several steps (see Drift skipping and Failed runs leave their window open). Window starts and ends SHALL always be points of the schedule's sequence.

#### Scenario: First window
- **WHEN** a task without backfill is registered on a running scheduler and runs for the first time
- **THEN** its window starts at the registration time and ends at the schedule's next run time

#### Scenario: First window of a task registered before Start
- **WHEN** an interval task of 10 seconds is registered on an idle scheduler and the scheduler is started 1 minute later
- **THEN** its first window starts at the Start time and ends 10 seconds later, and the run is not skipped

#### Scenario: Late start does not shift windows
- **WHEN** an interval task of 10 seconds with window [T, T+10s) starts its run 2 seconds late
- **THEN** its next window is [T+10s, T+20s), not [T+10s, T+22s)

#### Scenario: Windows stay on the grid over time
- **WHEN** an interval task of 10 seconds runs 100 times, each run starting with a small delay
- **THEN** the 100th window ends exactly 1000 seconds after the first window's start

## ADDED Requirements

### Requirement: Failed runs leave their window open
A run that returns an error, panics or is cancelled SHALL NOT mark its window as covered. For a task that is not backfilling, the next window SHALL start at the failed window's start and end at the first point of the schedule's sequence after the time the failure was handled, so the failed span is merged into the next run as for a drift skip, but without invoking the skip callback. Run counts, the last error and the callbacks SHALL be updated as for any errored run.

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

### Requirement: Failed backfill windows are retried
When a run of a backfilling task fails, the task SHALL run the same window again, with the same start and end. The retry SHALL become due 500 milliseconds after the failed run returned and SHALL start as soon as the scheduler can run it. Retries SHALL continue until the window succeeds, after which backfilling continues with the next window. The retry delay is fixed and not configurable.

#### Scenario: Backfill run fails
- **WHEN** a backfilling interval task of 10 seconds with NotBefore 100 seconds in the past fails its run for window [-80s, -70s)
- **THEN** 500 milliseconds later it runs window [-80s, -70s) again

#### Scenario: Backfill continues after a successful retry
- **WHEN** the retried run for window [-80s, -70s) succeeds
- **THEN** the task immediately runs window [-70s, -60s) and keeps backfilling

#### Scenario: Retries are not skipped for drift
- **WHEN** a backfilling task with MaxDrift 1 second fails the same window five times
- **THEN** each retry runs, about 500 milliseconds apart, and the skip callback is not called
