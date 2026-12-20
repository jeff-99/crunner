# Design

## Context

`scheduleWindow` computes a task's next window. For a first window it calls `Next` once. After a skip or a failed window it knows the end of the missed window (`skippedEnd`) and steps: `for !end.After(now) { end = Next(start, &end) }`, which checks that each step advances, and leaves the loop when the result is after `now`. `now` is read once before the loop, and `fireAfter` is later computed from it. The loop runs on the main loop goroutine with a context that is cancelled on Stop or after the schedule timeout.

## Goals / Non-Goals

**Goals:**
- Catching up costs constant time for built-in schedules and cannot outlive a Stop for any schedule.
- Timer delays are measured from the moment they are set.

**Non-Goals:**
- Changing which window is chosen. The result must be the same point the stepping loop would reach.
- Making custom schedules fast. They keep stepping, with cancellation and the existing schedule timeout.

## Decisions

- **Check the context in every iteration.** The loop returns the context's error when `ctx.Err() != nil`. It already receives a context bounded by the schedule timeout, so the loop is bounded too.
- **An unexported fast-forward interface.** `type fastForwarder interface { firstAfter(ctx, windowStart, end, now time.Time) (time.Time, error) }`. `scheduleWindow` uses it when the schedule implements it. For `IntervalSchedule` the answer is `end + k*interval` with `k = floor((now - end) / interval) + 1`, which is the first point of the sequence `end + n*interval` after `now`. For `CronSchedule` it is `parsed.Next(max(end, now))`, which is the first match after both, and every match is a point of the sequence whatever the starting point. `OnceSchedule` is not iterative and needs none. Considered: exporting the interface so custom schedules can implement it. Rejected for now; it can be added without breaking anyone.
- **Keep the stepping loop for everything else,** unchanged except for the context check.
- **Re-read the clock.** After the window is computed, `now = time.Now()` is read again before `fireAfter` is derived, and the "expected time in the past" and drift decisions use it.

## Risks / Trade-offs

- [The fast path must agree with the stepping loop] → A property-style test compares both for random intervals, offsets and times, and for several cron expressions across a daylight-saving change.
- [A custom schedule that never advances still ends in the existing "schedule did not advance" error] → Unchanged.
