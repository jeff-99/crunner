## ADDED Requirements

### Requirement: Catching up is bounded
When a task's next window must be computed past points of its schedule that are already in the past, as after a skip for drift, a failed window or a restart after downtime, the scheduler SHALL reach the first point after the current time without blocking other tasks for longer than the schedule timeout, SHALL stop doing so when the scheduler is stopped, and SHALL measure the delay until that point from the time at which it is armed. For the interval and cron schedules the result SHALL be the same point as stepping through the points one at a time would give.

#### Scenario: Long outage on a short interval
- **GIVEN** a task with an interval of 1 millisecond whose saved state is 30 days old
- **WHEN** the scheduler is started
- **THEN** its next window is computed within one second of wall-clock time and other tasks are not delayed by it

#### Scenario: Same point as stepping
- **WHEN** the next window after a skip is computed for an interval or cron schedule
- **THEN** it ends at the same point as repeated calls to the schedule's Next would reach

#### Scenario: Stop during catch-up of a custom schedule
- **GIVEN** a custom schedule that advances one second per Next call and a task whose catch-up needs millions of calls
- **WHEN** the scheduler is stopped
- **THEN** the catch-up ends promptly and Stop returns

#### Scenario: Delay measured from when the timer is armed
- **GIVEN** a custom schedule whose Next takes two seconds
- **WHEN** a task's next window is computed
- **THEN** the run fires at the window's expected time, not two seconds later
