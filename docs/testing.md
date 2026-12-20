# Testing your tasks

Code that depends on time is slow to test and flaky. Go's `testing/synctest` package (Go 1.25 and later) fixes
both: inside a "bubble", time is fake, and it only moves forward when every goroutine in the bubble is blocked.
A test that sleeps for three days returns at once, and the scheduler behaves exactly as it would in real time.
crunner's own tests are written this way, so the repository has plenty of examples.

## Recipe

```go
func TestDailyExportCoversEveryWindowOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := crunner.New()

		var mu sync.Mutex
		var windows []crunner.Window
		err := scheduler.RegisterTask(
			func(ctx context.Context, inv *crunner.Invocation) error {
				mu.Lock()
				defer mu.Unlock()
				windows = append(windows, inv.Window())
				return nil
			},
			crunner.Every(24*time.Hour),
			crunner.WithID("daily-export"),
			crunner.WithMaxDrift(time.Hour),
		)
		assert.NoError(t, err)
		assert.NoError(t, scheduler.Start(t.Context()))

		time.Sleep(3*24*time.Hour + time.Minute) // instant: the clock only advances when every goroutine is blocked
		synctest.Wait()                          // let the scheduler finish what it is doing
		assert.NoError(t, scheduler.Stop(context.Background()))

		mu.Lock()
		defer mu.Unlock()
		if assert.Len(t, windows, 3) {
			for i, w := range windows {
				assert.Equal(t, 24*time.Hour, w.Duration())
				if i > 0 {
					assert.Equal(t, windows[i-1].End, w.Start, "windows are contiguous")
				}
			}
		}
	})
}
```

This test is in the repository as `recipe_test.go`, so it is compiled and run with the rest of the suite.

## What to know

- **Create the scheduler inside the bubble**, in the function you pass to `synctest.Test`. Timers and
  goroutines created outside it use the real clock.
- **`time.Sleep` advances the clock; `synctest.Wait` lets goroutines settle.** Sleep past the moment you want to
  observe (here, a minute after the third run), then call `Wait` so that the scheduler has finished recording
  the last run before you assert.
- **Use the in-memory state store inside a bubble** (the default). A real database connection does I/O that
  the bubble cannot see as blocked, so the clock may not advance as you expect. To test resuming after a
  restart, share one `crunner.NewMemoryStateStore()` between two schedulers, as many of crunner's tests do.
- **Stop the scheduler before the function returns.** A bubble ends only when all its goroutines have; a
  scheduler left running would block the test.
- **Read windows from `inv.Window()`**, not from `time.Now()`: windows are deterministic, wall-clock reads in
  your task are not what the scheduler decided.
- **Test failure paths the same way:** return an error from the task, give it `WithRetry`, a short
  `WithMaxDrift`, or `WithMaxConcurrentRuns(1)` and a second task that holds the slot, and assert on the
  windows and the status in `scheduler.Task(id)`.

To unit test what a task does, without the scheduler, keep the work in a function that takes the window as
plain values and let the task be a thin wrapper:

```go
func exportWindow(ctx context.Context, start, end time.Time) error { /* the work */ }

task := func(ctx context.Context, inv *crunner.Invocation) error {
	w := inv.Window()
	return exportWindow(ctx, w.Start, w.End)
}
```

`exportWindow` is then tested like any function, and the scheduler tests above cover how it is called. An
`Invocation` cannot be built outside the scheduler.
