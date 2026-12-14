# run-admission Specification

## Purpose
Controls how many task runs execute at once across a scheduler and in which order waiting runs are started, so a burst of triggers cannot overload the host and less important tasks are not starved.

## Requirements

### Requirement: Concurrent run limit
The scheduler SHALL NOT execute more task runs at the same time than its maximum concurrent runs. A limit of 0, the default, SHALL mean unlimited: every run that is due starts immediately, as without this capability. The limit SHALL apply to task runs only. Success, error, skip and removed callbacks invoked outside a run SHALL NOT occupy a slot.

#### Scenario: Limit caps parallel runs
- **GIVEN** a scheduler with a maximum of 2 concurrent runs and 5 tasks whose runs each take 10 seconds
- **WHEN** all 5 tasks become due at the same moment
- **THEN** exactly 2 runs execute at once, and the remaining 3 start only as slots become free

#### Scenario: No limit by default
- **WHEN** 100 tasks become due at the same moment on a scheduler created without a concurrent-run limit
- **THEN** all 100 runs start immediately

#### Scenario: Skip callback does not take a slot
- **GIVEN** a scheduler with a maximum of 1 concurrent run, whose slot is taken by a running task
- **WHEN** another task's run is skipped for drift and its skip callback blocks
- **THEN** the skip callback runs, and the next queued run starts as soon as the running task returns

### Requirement: Ready queue
A run that becomes due while a slot is free SHALL start immediately. A run that becomes due while every slot is taken SHALL wait in a ready queue instead of being skipped or dropped. Whenever a slot becomes free, the scheduler SHALL start the highest-ranked queued run that is still allowed to run. Ranking SHALL apply only among runs that are waiting: it SHALL NOT delay a run that finds a free slot. A task SHALL have at most one queued or executing run at a time.

#### Scenario: Run waits for a slot
- **GIVEN** a scheduler with a maximum of 1 concurrent run, whose slot is taken by a run that takes 3 seconds, and a task with MaxDrift 30 seconds that becomes due
- **WHEN** the running task returns
- **THEN** the waiting task starts immediately, about 3 seconds after it was due, and its window is the one it was due for

#### Scenario: First runs take the free slots
- **GIVEN** a scheduler with a maximum of 10 concurrent runs and 100 tasks of differing priorities that become due at the same moment
- **WHEN** the runs reach the scheduler
- **THEN** the first 10 runs to arrive start immediately, whatever their priority, and the other 90 wait and start in ranked order as slots free up

#### Scenario: Removed while queued
- **WHEN** a task with a queued run is removed or replaced
- **THEN** that queued run is never executed

### Requirement: Queue ordering
Queued runs SHALL be ranked by effective priority, highest first. Ties SHALL be broken by the least time left until the run would exceed its maximum drift, and remaining ties by the order in which the runs were queued, earliest first.

#### Scenario: Higher priority first
- **GIVEN** a scheduler with a maximum of 1 concurrent run and a full slot, with queued runs of tasks with priority 0, 10 and 5
- **WHEN** slots become free one after another
- **THEN** the runs start in the order priority 10, 5, 0

#### Scenario: Closest to its drift limit first
- **GIVEN** two queued runs with equal effective priority, one with 4 seconds left before it exceeds its MaxDrift and one with 20 seconds left
- **WHEN** a slot becomes free
- **THEN** the run with 4 seconds left starts first

#### Scenario: Queued earlier first
- **GIVEN** two queued runs with equal effective priority and equal time left before their drift limit
- **WHEN** a slot becomes free
- **THEN** the run that was queued first starts first

### Requirement: Fairness boost after skips
A task's effective priority SHALL be its priority plus a boost. Each consecutive run of the task skipped for drift SHALL raise its boost by 1, up to a maximum of 5. The boost SHALL reset to 0 when a run of the task starts.

#### Scenario: Boost grows with consecutive skips
- **WHEN** a task with priority 0 has had 3 consecutive runs skipped for drift and its next run is queued
- **THEN** that run is ranked with effective priority 3

#### Scenario: Boost is capped
- **WHEN** a task with priority 0 has had 8 consecutive runs skipped for drift
- **THEN** its next queued run is ranked with effective priority 5

#### Scenario: Starved task eventually runs
- **GIVEN** a scheduler with a maximum of 1 concurrent run, a task with priority 0 and a competing task with priority 3 that always becomes due at the same moment
- **WHEN** the priority 0 task has been skipped for drift 4 times in a row
- **THEN** its next run ranks above the priority 3 task's run and starts first

#### Scenario: Boost resets after a run
- **WHEN** a boosted task's run starts
- **THEN** its next queued run is ranked with its plain priority

### Requirement: Backfill runs take slots
Each backfill run SHALL take a slot like any other run. After a backfill run returns, the task's next backfill run SHALL be queued again and ranked with the other queued runs by the same rules. A backfill run is never skipped for drift and therefore gets no fairness boost.

#### Scenario: Backfill does not monopolise slots
- **GIVEN** a scheduler with a maximum of 1 concurrent run, a task backfilling 100 past windows, and a task with priority 10 that becomes due
- **WHEN** the current backfill run returns
- **THEN** the priority 10 task's run starts before the next backfill run
