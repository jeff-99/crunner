# Tasks

## 1. Drain

- [ ] 1.1 Add the drain request channel and the draining flag; make `Drain` move the state to stopping, send the request, and wait on the existing drain goroutine and the caller's context; verify `Drain` on an idle scheduler returns nil and that `Start` during a drain returns an error
- [ ] 1.2 In the main loop, handle the drain request by stopping all timers, dropping the ready queue and pending retries, and by cancelling the scheduler context when no run is executing, immediately or after the last result is handled; verify with `testing/synctest` tests for scenarios "Running task finishes and is recorded", "Nothing new starts" and "Queued runs are dropped"
- [ ] 1.3 Finalise a pending retry on drain with the same code path as a retry dropped in the queue; verify scenario "Pending retry finalised" against a recording store
- [ ] 1.4 On the caller's context ending, cancel the scheduler context and return an error wrapping the context's error; make `Stop` during a drain cancel at once; verify scenarios "Drain bounded by context" and "Stop escalates a drain"
- [ ] 1.5 Verify scenario "Restart after a drain" with a second scheduler on the same store, and run concurrent `Drain`, `Stop`, `Start` and registration under the race detector

## 2. Documentation and integration

- [ ] 2.1 Document `Drain`, the difference between `Drain` and `Stop` (finish and record versus cancel and replay), and a signal-handling example that drains with a deadline and then stops; verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
