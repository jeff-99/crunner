# Proposal

## Why

After a run is skipped for drift, a failed window or a restart after downtime, the scheduler works out the next window by calling `Schedule.Next` once per missed point until the result is in the future (`scheduleWindow`, the loop over `skippedEnd`). It runs on the main loop, which also starts every task's runs and handles every result, and the loop never checks whether the scheduler has been stopped. A task with a 1 ms interval that resumes after 30 days of downtime iterates about 2.6 billion times, and `Stop` and every other task wait for it. An independent review found this.

## What Changes

- The catch-up loop checks, on every step, whether the scheduler has been stopped, and ends at once when it has.
- A catch-up that ends because the scheduler stopped is not reported as a schedule failure: nothing is logged at error and no failure metric is counted.
- Nothing else changes. The windows that run, the schedule timeout and the stepping itself are unchanged.

## Capabilities

### New Capabilities

### Modified Capabilities
- `task-execution`: a new requirement that catching up ends when the scheduler stops.

## Impact

- Code: the catch-up loop in `scheduleWindow` in `scheduler.go`, and a test in `scheduler_test.go`.
- Behaviour: a stop during a long catch-up takes effect at once. Catch-up speed is unchanged, so a very long outage on a very short interval still takes as long to step through as before, until the scheduler is stopped.
- Dependencies: none.
