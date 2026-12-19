## MODIFIED Requirements

### Requirement: Cron schedule
The library SHALL provide a cron schedule, constructed with `Cron(spec, options...)` and returned as the concrete `CronSchedule` type or an error. It is built from a standard 5-field cron expression or, with the seconds option, a 6-field expression with seconds, including `@` descriptors, and is evaluated in the time zone given by the location option. The schedule SHALL expose the expression, the location and the seconds setting it was built from as exported fields. When no location option is given, or it is nil, the local time zone SHALL be used. Every next-run computation, including the first run of a task, SHALL evaluate the expression in that time zone. A `CRON_TZ=` or `TZ=` prefix in the expression SHALL set the time zone when no location option is given. A prefix combined with a location option SHALL be rejected with an error. A prefix without a time zone name, or without an expression after it, SHALL be rejected with an error. An expression that can never match a time, such as 31 February, SHALL be rejected with an error. Computing the next run SHALL return an error, not the zero time, when no matching time exists.

#### Scenario: Valid expression
- **WHEN** a cron schedule is created from `*/5 * * * *`
- **THEN** the task runs at every minute divisible by five

#### Scenario: Seconds field
- **WHEN** a cron schedule is created with the seconds option from `* * * * * *`
- **THEN** the task runs every second

#### Scenario: Invalid expression
- **WHEN** a cron schedule is created from an invalid expression
- **THEN** an error is returned

#### Scenario: Six fields without seconds option
- **WHEN** a cron schedule is created from `* * * * * *` without the seconds option
- **THEN** an error is returned

#### Scenario: Fields can be read back
- **WHEN** a cron schedule is created from `0 9 * * *` with location `America/New_York` and the seconds option
- **THEN** its exported fields report the expression `0 9 * * *`, the location `America/New_York` and seconds enabled

#### Scenario: Nil time zone
- **WHEN** a cron schedule is created without a location option, or with a nil location, and its next run is computed with and without a last run time
- **THEN** no panic occurs and the next run is computed in the local time zone

#### Scenario: First run honours the time zone
- **WHEN** a cron schedule `0 9 * * *` is created with location `America/New_York` and its first next run is computed from 2026-01-01T12:00:00Z
- **THEN** the next run is 2026-01-01T09:00:00 America/New_York (14:00:00Z)

#### Scenario: Later runs honour the time zone
- **WHEN** the same schedule computes its next run after a last run at 2026-01-01T14:00:00Z
- **THEN** the next run is 2026-01-02T09:00:00 America/New_York

#### Scenario: Prefix overrides the time zone
- **WHEN** a cron schedule is created from `CRON_TZ=Asia/Tokyo 0 9 * * *` without a location option
- **THEN** runs occur at 09:00 Asia/Tokyo

#### Scenario: Prefix and location option conflict
- **WHEN** a cron schedule is created from `CRON_TZ=Asia/Tokyo 0 9 * * *` with location `America/New_York`
- **THEN** an error is returned and no schedule is created

#### Scenario: Prefix without an expression
- **WHEN** a cron schedule is created from `CRON_TZ=UTC`, from `TZ=UTC`, or from `CRON_TZ=UTC ` with only spaces after the prefix
- **THEN** an error is returned and nothing panics

#### Scenario: Prefix without a time zone name
- **WHEN** a cron schedule is created from `CRON_TZ= 0 9 * * *`
- **THEN** an error is returned

#### Scenario: Expression that never matches
- **WHEN** a cron schedule is created from `0 0 31 2 *`
- **THEN** an error is returned and no schedule is created

#### Scenario: Leap day is accepted
- **WHEN** a cron schedule is created from `0 0 29 2 *`
- **THEN** a schedule is returned and its next run is the next 29 February
