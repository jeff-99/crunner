# Design

## Context

The public surface today (`go doc github.com/jeff-99/crunner`):
- `New(...) Scheduler` returns an interface. The implementation is `internalScheduler`, which also appears in `SchedulerOption func(*internalScheduler)`.
- `schedule.go` exports `ParseCron` (it returns `cron.Schedule`), `WithCronSchedule` (it returns the unexported `cronSchedule`) and `WithIntervalSchedule` (it returns the unexported `intervalSchedule`). `At` returns `Schedule`.
- `SchedulingOptions` is exported and holds pointer fields for "unset" values and pointer-to-func callbacks. `validate.go` uses the callback pointers to tell "option given with a nil func" (rejected with `ErrInvalidOption`) from "no option" (accepted). `WithDefaultOptions()` returns the struct, and `RegisterTask` uses it as its starting point.
- `SchedulingOption` is `func(*SchedulingOptions)` and cannot fail. All checks live in `validateRegistration`, which collects every problem and joins them.
- `TaskInfo`, `TaskState`, `Stats`, `Invocation`/`InvocationInfo` and `InvocationRecord` describe overlapping facts with different names.

Logging (`WithLogger`, `WithSummaryInterval`) is changed by `replace-zerolog-with-slog` and `remove-summary-logging`, which merge before this change.

## Goals / Non-Goals

**Goals:**
- "Accept interfaces, return structs": constructors return concrete types, and `RegisterTask` keeps accepting `Schedule`.
- Remove third-party and unexported types from exported signatures.
- Validate each option where it is applied, without the pointer workaround.
- Use one name per concept across the snapshot, state, statistics and record types.
- Document every exported identifier.

**Non-Goals:**
- Any behaviour change other than rejecting a cron time-zone prefix combined with `WithLocation`.
- Logging and summaries (the two changes above).
- Making `SchedulerOption` fallible. `New` keeps clamping out-of-range values and returns no error.
- Changing the `sqlstore` schema or column names.
- Renaming `SchedulingOption`/`SchedulerOption`.

## Decisions

- **`New` returns `*Scheduler`.** The struct currently named `internalScheduler` is renamed to `Scheduler` and keeps its fields unexported. Callers that want to mock it define their own interface with the methods they use, which is the usual Go practice. Considered: keeping the interface. Rejected because every method added later would break implementers, and the option type would still leak `internalScheduler`.

- **Schedule constructors return concrete structs with exported fields.** The rule is to export fields by default and unexport a field only when the type needs it to behave correctly.
  - `IntervalSchedule{Interval time.Duration}`: all state is exported, and `Next` reads `Interval` directly.
  - `OnceSchedule{At time.Time}`: all state is exported.
  - `CronSchedule{Spec string; Location *time.Location; Seconds bool; parsed cron.Schedule}`: the exported fields record how the schedule was built and can be read back. `parsed` stays unexported because it is derived from them, and `Next` uses only `parsed`. The doc comment says that changing the exported fields does not re-parse: build a new schedule with `Cron` instead.

  All three types use value receivers, so `RegisterTask` stores a copy, and changing the caller's value later can neither affect the task nor race with it. Considered:
  - returning the `Schedule` interface (the previous version of this proposal). Callers could then neither name nor inspect what they built.
  - all-unexported fields with accessor methods. These add API surface without protecting anything that value semantics don't already protect.
  - parsing at registration so that `CronSchedule{Spec: ...}` literals work. Parse errors would move away from where the expression is written, and the scheduler would need a hook that ordinary `Schedule` implementations don't have.

- **Zero-value schedules are rejected at registration.** `validateRegistration` type-switches on the three built-in types (value and pointer forms):
  - a non-positive `Interval` is rejected, as today;
  - a zero `At` is rejected, as today;
  - a `CronSchedule` whose `parsed` is nil is rejected.

  All three are rejected with `ErrInvalidSchedule`. As a safety net, `CronSchedule.Next` returns an error instead of panicking when `parsed` is nil.

- **`Cron` takes functional options, `WithLocation` and `WithSeconds`.** `CronOption` is `func(*cronConfig)`. The names read naturally at the call site (`Cron(spec, WithLocation(ny))`), and the `CronOption` type keeps them from being passed as `SchedulingOption`s. New options can be added without changing the signature.

- **A time-zone prefix combined with `WithLocation` is an error.** `Cron` checks for a leading `CRON_TZ=` or `TZ=` before parsing. If one is found and `WithLocation` was applied, even with nil, `Cron` returns an error that names both. Two explicit and conflicting time zones are almost always a mistake, and the current rule that the prefix silently wins hides it. A prefix alone, or `WithLocation` alone, behaves as today. Considered: keeping the precedence rule, which is documented but surprising.

- **`ParseCron` becomes `parseCron`.** No replacement is exported. Callers validate an expression by calling `Cron` and checking the error.

- **`SchedulingOptions` becomes `schedulingOptions`, and `WithDefaultOptions` is removed.** No caller needs the struct, because options are applied by `RegisterTask`. The defaults move into an unexported `defaultSchedulingOptions()`. Callback fields become plain funcs, and nil means no callback. The other "unset" pointers (`NotAfter`, `NotBefore`, `MaxRuns`, `Timeout`, `Retry`) may stay pointers or become value-plus-flag fields. That is now an internal choice, made during implementation.

- **`SchedulingOption` is `func(*schedulingOptions) error`.** Each option checks its own argument:
  - `With*Callback(nil)`, `WithMaxRuns(n <= 0)`, a negative `WithMaxDrift` and an invalid `RetryPolicy` (the retry policy's own field rules) return an error from the option.
  - Checks that combine options stay in `validateRegistration`: a `NotAfter` that is not after `NotBefore`, backfill without `NotBefore`, a retry `InitialDelay` that is not below `MaxDrift`, and the schedule checks.

  `RegisterTask` applies every option even after one fails, wraps each option error with `ErrInvalidOption`, runs the cross-option checks, and joins everything with `errors.Join`, as today. The exported option type takes an unexported struct, so callers cannot write their own options. That is intended: options are a closed set. Considered: keeping options infallible and recording problems in a hidden `invalid []string` field (the previous version of this proposal), which is the same idea but awkward.

- **One name per concept.**
  - `Stats` is the canonical set: `Count`, `Succeeded`, `Failed`, `LastRun`, `LastSuccess`, `LastFailure`, `LastError error`.
  - `TaskInfo` embeds `Stats` and keeps its own fields (`ID`, `NextRunTime`, `Window`, `Running`, `Queued`, `Priority`, `Tags`, `Suspended`).
  - `TaskState` uses the same names, but `LastError` stays a string because error values aren't persisted, so it cannot embed `Stats`.
  - `InvocationRecord` follows `InvocationInfo`: `ID`, `ExpectedAt`, `StartedAt`, `FinishedAt` and `SkippedAt`. `TaskID`, `Tags`, `Attempt`, `Window`, `Outcome`, `Error` and `Annotations` are unchanged.
  - The `Outcome` constants are prefixed (`OutcomeSucceeded`, `OutcomeFailed`, `OutcomeSkipped`) to match `Completed*`, and gain `String()`.

  Considered: embedding `Stats` in `TaskState` with an error-to-string conversion. Rejected because a string type in the persisted struct is clearer than an `error` that never round-trips.

- **No aliases or deprecated names.** Following the project rules, the old identifiers are removed outright.

## Risks / Trade-offs

- [Exported `CronSchedule` fields can be changed without re-parsing, so a changed copy no longer describes what it computes] → The doc comment says so. The scheduler's stored copy is unaffected, so scheduling stays correct.
- [Making options fallible changes when a problem is detected, not which registrations are rejected] → The existing `TestRegisterTaskValidation` cases must pass unchanged, including the "all problems together" case.
- [A large mechanical diff across the library, `sqlstore`, tests and examples, and in downstream projects and `add-cron-daemon`] → One PR with the migration table, so no half-migrated API ships.
- [Ordering with the logging changes] → This change is rebased after them, and the rebase conflicts are mechanical.
- [The cron prefix conflict is the only behaviour change, and callers that relied on the prefix winning will now get an error at construction] → The error is raised at `Cron`, before registration, names both time zones, and appears in the migration table.
