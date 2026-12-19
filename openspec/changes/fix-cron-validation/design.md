# Design

## Context

`Cron` strips nothing itself: it detects a `CRON_TZ=` or `TZ=` prefix with `cronTimeZonePrefix` to choose the location, then passes the whole string, prefix included, to `robfig/cron`'s parser, which handles the prefix itself. In `robfig/cron` v3.0.1 a spec that is only a prefix (`CRON_TZ=UTC`) makes the parser search for a space, get -1, and slice with it, which panics. The parser returns a schedule for `0 0 31 2 *` because the fields are individually valid; `Next` then searches five years ahead, finds nothing and returns the zero time.

## Goals / Non-Goals

**Goals:**
- No input to `Cron` can panic.
- A schedule that can never fire is an error at construction, where the caller is writing the expression.

**Non-Goals:**
- Replacing the parser (`replace-robfig-cron-parser` is a separate change).
- Changing DST or time-zone behaviour.

## Decisions

- **Validate the prefix before calling the parser.** If `cronTimeZonePrefix` finds a prefix, `Cron` requires a non-empty zone name and a non-empty remainder after the first space, and returns an error naming the problem otherwise. An empty zone name (`CRON_TZ= 0 9 * * *`) is rejected too: `time.LoadLocation("")` would silently return UTC. This keeps the parser from ever seeing a prefix-only spec, so it does not depend on the parser's fix.
- **Reject an expression that never matches at construction.** After parsing, `Cron` computes the first match from the current time in the schedule's location. A zero result means no time in the parser's five-year search window matches, and `Cron` returns an error. A leap-day expression (`0 0 29 2 *`) passes today because the next 29 February is at most four years away. Only in the years before 2100, which is not a leap year, is the next one more than five years away, and the parser finds no match there.
- **`Next` reports an error for a zero result.** A `CronSchedule` built by `Cron` is checked at construction, so this only triggers if a match disappears later, for example a leap-day expression asked about at 2096-03-01. It returns an error describing the missing match, not `ErrNoMoreRuns`, because the schedule is not exhausted by design. The existing error for a schedule that was not built by `Cron` stays.

## Risks / Trade-offs

- [A leap-day expression asked for near 2100 is rejected or errors] → Rare and unfixable without replacing the parser; documented in the `Cron` comment.
- [`time.Now()` in the constructor makes the result depend on when it is called] → Only for the never-matching check, whose answer does not change for any realistic expression.
