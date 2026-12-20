# Tasks

## 1. Retry

- [ ] 1.1 Add a `loadRetryCh` and a per-unit retry delay; on a failed load in `restore`, arm a `time.AfterFunc` with the current delay (1 s, doubling to 1 min) that sends the unit on `loadRetryCh`, and handle that channel in the main loop by calling `scheduleTask` for a unit that is still the registered one; verify with a `testing/synctest` test that a store failing then recovering is loaded again and the task is scheduled from its saved covered-until point without a Start (scenario "Recovered without restart")
- [ ] 1.2 Verify the delays with a failing store that records the time of each `Load` over 10 simulated minutes (scenario "Backoff between attempts"); reset the delay after a successful load
- [ ] 1.3 Stop the pending retry timer when the unit is released by Stop, removal or replacement, and drop a fired retry whose unit is no longer registered; add `testing/synctest` tests for removal and for stop (scenarios "Retry cancelled by removal" and "Retry cancelled by stop")
- [ ] 1.4 Log the first failure of a streak at error and repeats at debug, and log "Task state loaded" at info when a retry succeeds; verify with a recording handler that 10 failed attempts produce one error record and one info record after recovery
- [ ] 1.5 Verify the existing scenarios still hold: a failed load does not start a backfill from NotBefore, and a stop and start still loads again

## 2. Integration

- [ ] 2.1 Verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
