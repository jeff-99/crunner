# task-retries Specification

## Purpose
Defines how a task retries a failed attempt within one invocation: the retry policy, the invocations and attempts that result, the retry budget set by MaxDrift and the schedule, and how retries behave during backfill.

## Requirements

### Requirement: Retry policy
A task SHALL accept an optional retry policy at registration, consisting of a maximum number of retries, an initial delay, a multiplier and a maximum delay. Without a policy, every invocation SHALL have exactly one attempt. The delay before retry n (n starting at 1) SHALL be the initial delay multiplied by the multiplier to the power n-1, limited to the maximum delay when that is greater than 0. A multiplier of 0 SHALL mean 2, and a multiplier of 1 SHALL give a constant delay. Delays SHALL be deterministic: no jitter is applied.

#### Scenario: Exponential delays
- **WHEN** a task has a policy with 3 retries, initial delay 1 second and multiplier 0, and every attempt fails
- **THEN** its retries become due 1, 2 and 4 seconds after the attempt before them returned

#### Scenario: Maximum delay
- **WHEN** a task has a policy with 4 retries, initial delay 1 second, multiplier 3 and maximum delay 5 seconds, and every attempt fails
- **THEN** its retries become due 1, 3, 5 and 5 seconds after the attempt before them returned

#### Scenario: Constant delay
- **WHEN** a task has a policy with 3 retries, initial delay 2 seconds and multiplier 1, and every attempt fails
- **THEN** each retry becomes due 2 seconds after the attempt before it returned

#### Scenario: No policy
- **WHEN** a task without a retry policy fails
- **THEN** it is not retried and its failure is handled as the invocation's final outcome

### Requirement: Invocations and attempts
An invocation SHALL be the work for one window and SHALL consist of one or more attempts, numbered from 1. Every attempt of an invocation SHALL have the same invocation ID, the same window and the same expected trigger time. A new invocation, with a new ID, SHALL start whenever the scheduler computes a window for the task, including when the same window is run again after a failed backfill invocation or after a restart. An invocation ends with its final outcome: an attempt that succeeds, an attempt that fails and is not retried, or a skip for drift.

#### Scenario: Retry keeps the window
- **WHEN** a task with a retry policy fails its first attempt for window [10s, 20s) and is retried
- **THEN** the second attempt has window [10s, 20s), expected trigger time 20s, attempt number 2, and the same invocation ID as the first

#### Scenario: Next window is a new invocation
- **WHEN** an invocation succeeds on its second attempt and the task later runs its next window
- **THEN** that run has a different invocation ID and attempt number 1

### Requirement: Retry budget
A failed attempt of an invocation whose window is not backfilling SHALL be retried only when its retry is due before both the window end plus the task's MaxDrift and the task's next scheduled time, which is the first point of the schedule's sequence after the window end. Otherwise the attempt SHALL be the invocation's final outcome and the window SHALL be merged forward as for any failed run, without invoking the skip callback and without changing the task's queue priority boost. A retry that waits in the ready queue SHALL be subject to the drift check measured from the window end; when it is no longer allowed to start, it SHALL NOT be executed and SHALL NOT count as a skip for drift, and the invocation's final outcome SHALL be the failure of its last executed attempt.

#### Scenario: Retry within budget
- **WHEN** an interval task of 1 hour with MaxDrift 10 minutes and a policy with 2 retries and initial delay 1 minute fails its first attempt for window [0h, 1h) at 1h
- **THEN** it retries window [0h, 1h) at 1h+1m

#### Scenario: Retry beyond MaxDrift
- **WHEN** an interval task of 1 hour with MaxDrift 10 minutes and a policy with 5 retries, initial delay 4 minutes and multiplier 2 fails every attempt for window [0h, 1h), the first at 1h
- **THEN** the first retry runs at 1h+4m, the second retry, due at 1h+12m, is not scheduled because that is past 1h+10m, the invocation fails at 1h+4m, the skip callback is not called, and the next invocation has window [0h, 2h)

#### Scenario: Retry would pass the next tick
- **WHEN** an interval task of 10 seconds with MaxDrift 1 minute and a policy with 3 retries, initial delay 4 seconds and multiplier 2 fails its first attempt for window [0s, 10s) at 10s and its retry at 14s
- **THEN** no retry is scheduled for 22s because the next tick is at 20s, and the next invocation has window [0s, 20s) and is triggered at 20s

#### Scenario: Retry dropped in the queue
- **GIVEN** a scheduler with a maximum of 1 concurrent run, and an interval task of 1 hour with MaxDrift 2 minutes and a policy with 1 retry and initial delay 1 minute whose first attempt for window [0h, 1h) failed at 1h
- **WHEN** its retry is queued at 1h+1m and the slot only becomes free at 1h+3m
- **THEN** the retry is not executed, the skip callback is not called, and the invocation's final outcome is the first attempt's failure

#### Scenario: Long retry delays the next tick
- **WHEN** an interval task of 10 seconds with MaxDrift 15 seconds retries window [0s, 10s) at 19s and that attempt succeeds at 30s
- **THEN** the next invocation, for window [10s, 20s), starts at 30s, 10 seconds late within MaxDrift, and is not skipped

### Requirement: Retries while backfilling
A failed attempt of an invocation whose window is backfilling SHALL be retried, after the policy's delay, as long as retries are left, regardless of MaxDrift and of the next scheduled time. When the invocation finally fails, the task SHALL run the same window again 500 milliseconds later as a new invocation, as without a retry policy.

#### Scenario: Backfill retries then re-runs
- **WHEN** a backfilling task with MaxDrift 1 second and a policy with 2 retries and initial delay 2 seconds fails every attempt for window [-80s, -70s)
- **THEN** attempts 2 and 3 run 2 and 4 seconds after the attempt before them, and 500 milliseconds after attempt 3 a new invocation for window [-80s, -70s) starts with attempt 1

#### Scenario: Backfill retry succeeds
- **WHEN** the second attempt of a backfilling invocation succeeds
- **THEN** the task continues with the next backfill window

### Requirement: Retryable outcomes
An attempt that returns an error, panics or exceeds its task timeout SHALL be retried according to the policy. An attempt whose error wraps an error created by the library's permanent error function SHALL NOT be retried and SHALL be the invocation's final failure; that error SHALL still unwrap to the error it was created from and SHALL be passed to callbacks, the store and telemetry unchanged. An attempt cancelled because the scheduler is stopping SHALL NOT be retried.

#### Scenario: Panic is retried
- **WHEN** a task with a policy of 1 retry panics in its first attempt
- **THEN** a second attempt runs for the same window

#### Scenario: Timeout is retried
- **WHEN** a task with a policy of 1 retry exceeds its task timeout in its first attempt
- **THEN** a second attempt runs for the same window

#### Scenario: Permanent error
- **WHEN** a task with a policy of 3 retries returns a permanent error wrapping `sql.ErrNoRows`
- **THEN** no retry is scheduled, the error callback is called once with an error that matches `sql.ErrNoRows`, and the window is merged forward

#### Scenario: Permanent nil
- **WHEN** the permanent error function is called with nil
- **THEN** it returns nil

#### Scenario: Stop is not retried
- **WHEN** an attempt is cancelled by Stop and returns the context error
- **THEN** no retry is scheduled

### Requirement: Interrupted retries
When the scheduler is stopped, or the task is removed or replaced, while a retry is waiting for its delay or in the ready queue, the retry SHALL NOT be executed and no record or state change SHALL be passed to the store for it; attempts that already finished SHALL keep their records. After the scheduler is started again, the task SHALL continue as after any restart, and the window SHALL be covered by a new invocation.

#### Scenario: Stop during backoff
- **WHEN** a task's first attempt for window [10s, 20s) fails, Stop is called during the backoff, and the scheduler is started again within MaxDrift
- **THEN** the pending retry never runs, the store holds one failed record for attempt 1, and a new invocation for window [10s, 20s) starts with attempt 1

#### Scenario: Removed during backoff
- **WHEN** a task is removed while its retry is waiting for its delay
- **THEN** the retry never runs and the task's removed callback is called once
