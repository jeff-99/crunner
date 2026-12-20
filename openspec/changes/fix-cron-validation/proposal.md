# Proposal

## Why

An independent review found two ways to build a `CronSchedule` that misbehaves, both reproduced against `main`:
- `Cron("CRON_TZ=UTC")` panics with `slice bounds out of range [:-1]`, inside the parser, because a time-zone prefix with nothing after it reaches `robfig/cron`.
- `Cron("0 0 31 2 *")` succeeds, and `Next` then returns the zero time (year 1) with no error. A task registered with it would be scheduled for year 1 and fire immediately as a very late run.

A constructor that can panic on user input, and a schedule that reports a nonsense time as success, are not acceptable in a library that is about to be published.

## What Changes

- `Cron` returns an error for a `CRON_TZ=` or `TZ=` prefix that has no time zone name or no expression after it, instead of panicking.
- `Cron` returns an error for an expression that can never match, such as 31 February.
- `CronSchedule.Next` returns an error, not the zero time, when no matching time exists.
- No other behaviour changes. Valid expressions, including 29 February, behave as before.

## Capabilities

### New Capabilities

### Modified Capabilities
- `schedules`: the "Cron schedule" requirement adds the rejection of a prefix without an expression and of an expression that never matches, and requires `Next` to report an error when there is no match.

## Impact

- Code: `schedule.go` (`Cron`, `cronTimeZonePrefix`, `CronSchedule.Next`) and `schedule_test.go`.
- Behaviour: expressions that used to be accepted but could never run are now rejected at construction. This is a bug fix, and it is a stricter constructor, so a caller that built such a schedule now gets an error.
- Dependencies: none. Independent of the other correctness changes.
