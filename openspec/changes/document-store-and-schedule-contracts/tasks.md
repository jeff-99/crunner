# Tasks

## 1. Behaviour

- [ ] 1.1 In `RegisterTask`, collect an `ErrInvalidOption` error for a nil `SchedulingOption` and continue with the others; verify with tests for a nil option alone and together with a nil task (scenarios "Nil option" and "Nil option with another problem")
- [ ] 1.2 In `New`, skip a nil `SchedulerOption`; verify with a test (scenario "Nil scheduler option")
- [ ] 1.3 Add tests for the store contract: `RemoveTask` concurrent with `Record` against `MemoryStateStore` under the race detector, and a store that returns the context's error when cancelled (scenarios "Delete concurrent with Record" and "Store honours cancellation")
- [ ] 1.4 Add tests for "Window repeats after a failed save" (a store whose `Record` fails once) and "Window repeats after a crash" (a second scheduler on the same store before the first saved), using `testing/synctest`, and for "Schedule that does not advance" and "Repeated calls give the same result" with the built-in schedules

## 2. Documentation

- [ ] 2.1 Document the concurrency, context and delivery contract on `StateStore` and `MemoryStateStore`, correcting the statement that calls happen on the main loop and saying what at-least-once means; verify `go doc StateStore` shows it
- [ ] 2.2 Document the `Schedule` contract (determinism, repeated calls, strictly later times, honouring the context) on the interface, and the defaults paragraph on `New`; add the zero `MaxDrift` remark to `WithMaxDrift`; verify with `go doc`
- [ ] 2.3 Verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
