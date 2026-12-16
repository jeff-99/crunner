## MODIFIED Requirements

### Requirement: Consecutive failure limit
A scheduler SHALL suspend a task after a maximum number of consecutive failed invocations, 10 by default, configured once for the scheduler. A value of 0 SHALL mean tasks are never suspended, and a negative value SHALL be treated as 0. An invocation whose final attempt returns an error, panics or is cancelled SHALL count as one failure, however many attempts it had; attempts that are retried SHALL NOT count. A successful invocation SHALL reset the task's count to 0. An invocation skipped for drift SHALL neither count nor reset it.

#### Scenario: Success resets the count
- **WHEN** a task on a scheduler with the default limit fails 9 times in a row, then succeeds, then fails 9 times again
- **THEN** it is not suspended

#### Scenario: Skips do not count
- **WHEN** a task on a scheduler with limit 3 fails twice, is skipped for drift twice, and fails once more
- **THEN** it is suspended after that third failure

#### Scenario: Limit 0 never suspends
- **WHEN** a task on a scheduler with limit 0 fails 100 times in a row
- **THEN** it is not suspended and keeps being scheduled

#### Scenario: Retried attempts do not count
- **WHEN** a task on a scheduler with limit 2 and a policy of 3 retries fails all four attempts of one invocation
- **THEN** it is not suspended and its consecutive failure count is 1

#### Scenario: Success on a retry resets the count
- **WHEN** a task on a scheduler with limit 3 has failed two invocations, and its third invocation fails its first attempt and succeeds on the retry
- **THEN** it is not suspended and its consecutive failure count is 0

#### Scenario: Stuck backfill with retries
- **WHEN** a backfilling task on a scheduler with limit 2 and a policy of 1 retry keeps failing the same window
- **THEN** it is suspended after its second failed invocation, which is its fourth failed attempt
