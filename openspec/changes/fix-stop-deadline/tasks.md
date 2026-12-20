# Tasks

## 1. Bounded stop

- [ ] 1.1 Add a test where a custom schedule's `Next` blocks for 3 seconds (ignoring its context) after the first run and `Stop` is called with a 300 ms context; verify it fails before the fix (returns after about 3 seconds) and returns `context.DeadlineExceeded` after about 300 ms once fixed (scenario "Stop bounded by context with a blocked schedule")
- [ ] 1.2 In `beginStop`, stop waiting for `loopDone` under `lifecycleMu`: create `drained` and its goroutine first, and make the goroutine wait for `loopDone`, then `wg.Wait`, then mark the scheduler idle and close `drained`; verify the existing Stop tests (waits for running tasks, bounded by context, start while draining, idle after draining, drops queued runs) pass unchanged
- [ ] 1.3 Add a test that, while a Stop is waiting for the blocked schedule, Start returns its error at once and a second Stop with a short context returns when its own context ends (scenario "Start and Stop do not block on a draining stop"); verify with the race detector
- [ ] 1.4 Add a test that after a timed-out Stop the scheduler stays stopping with nothing scheduled, and a second Stop with a longer context waits for the same drain and returns no error once the blocked work is released (scenario "Timed-out Stop leaves the scheduler stopping")

## 2. Documentation and integration

- [ ] 2.1 Document on the `Schedule` interface that `Next` must return promptly when its context is cancelled, and that a call that does not keeps the scheduler from becoming idle after a Stop; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
