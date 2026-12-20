# Proposal

## Why

After a run is skipped for drift, a failure that leaves its window open, or a restart after downtime, the scheduler works out the next window by calling `Schedule.Next` once per missed point until the result is in the future (`scheduleWindow`, the loop over `skippedEnd`). This runs on the main loop, which also dispatches every other task's runs and handles their results. Two problems follow, both found in an independent review:
- The loop never checks whether the scheduler has been stopped. A task with a 1 ms interval that resumes after 30 days of downtime iterates about 2.6 billion times, blocking every other task and `Stop`, for as long as the arithmetic takes.
- The timer delay is computed from a `now` read before the loop, so time spent in a slow `Next` or a long catch-up is not subtracted, and the run fires later than the schedule says.

Built-in schedules can answer "the first point after now" directly. A catch-up loop is only needed for custom schedules, which cannot.

## What Changes

- The catch-up loop stops as soon as the scheduler's context ends.
- `IntervalSchedule` and `CronSchedule` compute the first point after the current time directly, with the same result as stepping through the points one at a time, so catching up takes constant time for them.
- The timer delay is computed from the current time after the window is known.
- No API changes. Custom schedules keep the stepping behaviour.

## Capabilities

### New Capabilities

### Modified Capabilities
- `task-execution`: a new requirement for how the scheduler catches up after downtime or a skip.

## Impact

- Code: `scheduleWindow` in `scheduler.go`, an unexported fast-forward method on the built-in schedules in `schedule.go`, and tests in `schedule_test.go` and `scheduler_test.go`.
- Behaviour: no change in which windows run. Catch-up after a long outage no longer blocks the scheduler, and a stopped scheduler is not kept busy.
- Dependencies: none.
