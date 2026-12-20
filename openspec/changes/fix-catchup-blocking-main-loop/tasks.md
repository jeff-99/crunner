# Tasks

## 1. Bounded catch-up

- [ ] 1.1 Add a failing test first: an interval task of 1 ms with saved state 30 days old (a store seeded with a covered-until point), measured in real time without `synctest`, asserting that `Start` followed by the first scheduling completes within one second (scenario "Long outage on a short interval"); confirm it fails or times out on `main`
- [ ] 1.2 Check `ctx.Err()` in every iteration of the catch-up loop and return the context's error; add a test with a custom schedule that advances one second per call, asserting that Stop returns promptly during catch-up (scenario "Stop during catch-up of a custom schedule")
- [ ] 1.3 Add the unexported fast-forward method to `IntervalSchedule` and `CronSchedule` and use it in `scheduleWindow` when the schedule implements it; verify 1.1 passes
- [ ] 1.4 Add a property-style test comparing the fast-forward result with stepping through `Next` for random intervals, window ends and times, and for cron expressions including one that crosses a daylight-saving change (scenario "Same point as stepping")
- [ ] 1.5 Re-read the clock after the window is computed and derive `fireAfter` and the late-start decision from it; add a `testing/synctest` test with a schedule whose `Next` sleeps two seconds (scenario "Delay measured from when the timer is armed")

## 2. Integration

- [ ] 2.1 Verify `go vet ./...` and `go test -race ./...` pass (high counts with `-skip /5_days`)
