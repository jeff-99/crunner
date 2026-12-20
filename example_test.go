package crunner_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	s "github.com/jeff-99/crunner"
)

// ScheduledTasks and Task return read-only snapshots, including the IDs of tasks registered without
// an explicit ID.
func ExampleScheduler_ScheduledTasks() {
	scheduler := s.New()
	task := func(ctx context.Context, inv *s.Invocation) error { return nil }

	_ = scheduler.RegisterTask(task, s.Every(time.Minute), s.WithID("report"))
	_ = scheduler.RegisterTask(task, s.Every(time.Hour), s.WithID("cleanup"))

	for _, info := range scheduler.ScheduledTasks() {
		fmt.Println(info.ID, info.Count, info.Status)
	}

	info, found := scheduler.Task("report")
	fmt.Println(info.ID, found)

	// Output:
	// cleanup 0 idle
	// report 0 idle
	// report true
}

// A state store lets a task resume from its last successful window after a restart. Here a backfill is
// cut off in the middle of its fourth window; a new scheduler sharing the store continues from that window
// instead of starting over at NotBefore.
func ExampleWithStateStore() {
	store := s.NewMemoryStateStore()
	notBefore := time.Now().Add(-10 * time.Hour).Truncate(time.Hour)
	window := func(inv *s.Invocation) int { return int(inv.Window().Start.Sub(notBefore) / time.Hour) }
	options := []s.SchedulingOption{s.WithID("import"), s.WithBackfill(), s.WithNotBefore(notBefore)}

	reached := make(chan struct{})
	first := s.New(s.WithStateStore(store))
	_ = first.Start(context.Background())
	_ = first.RegisterTask(func(ctx context.Context, inv *s.Invocation) error {
		if window(inv) == 3 {
			close(reached)
			<-ctx.Done()
			return ctx.Err()
		}
		fmt.Println("first: window", window(inv))
		return nil
	}, s.Every(time.Hour), options...)
	<-reached
	_ = first.Stop(context.Background())

	resumed := make(chan struct{})
	var once sync.Once
	second := s.New(s.WithStateStore(store))
	_ = second.Start(context.Background())
	_ = second.RegisterTask(func(ctx context.Context, inv *s.Invocation) error {
		once.Do(func() {
			fmt.Println("second: window", window(inv))
			close(resumed)
		})
		return nil
	}, s.Every(time.Hour), options...)
	<-resumed
	_ = second.Stop(context.Background())

	// Output:
	// first: window 0
	// first: window 1
	// first: window 2
	// second: window 3
}

// A host that already runs an OpenTelemetry pipeline hands its providers to the scheduler. crunner only uses
// the OpenTelemetry API: it emits a span per run (the task receives its context), metrics for runs, skips,
// duration, drift and queue state, and log records for significant events, and it never shuts down or
// flushes the providers. Without options it uses the global providers. The task ID is a metric attribute,
// so hosts that register unbounded numbers of tasks should drop it with a metric view.
func ExampleWithTracerProvider() {
	scheduler := s.New(
		s.WithTracerProvider(tracenoop.NewTracerProvider()),
		s.WithMeterProvider(metricnoop.NewMeterProvider()),
	)
	_ = scheduler.Start(context.Background())
	_ = scheduler.RegisterTask(s.SimpleTask(func(ctx context.Context) error { return nil }),
		s.Every(time.Minute), s.WithID("report"))
	_ = scheduler.Stop(context.Background())
	fmt.Println("telemetry configured")

	// Output:
	// telemetry configured
}

// The scheduler logs through a standard-library *slog.Logger and discards all output by default. Its most
// verbose messages use LevelTrace, which sits below debug, so set it as the handler's minimum level to see them.
func ExampleWithLogger() {
	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: s.LevelTrace,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey && a.Value.Any().(slog.Level) == s.LevelTrace {
				a.Value = slog.StringValue("TRACE")
			}
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	})
	scheduler := s.New(s.WithLogger(slog.New(handler)))
	_ = scheduler.RegisterTask(func(ctx context.Context, inv *s.Invocation) error { return nil },
		s.Every(time.Minute), s.WithID("report"))

	// Output:
	// level=INFO msg="Task registered" task=report
	// level=TRACE msg="Scheduler not running, task registered but not scheduled yet" task=report
}

// Health reports whether the scheduler is running with no stalled task, which is what a readiness probe
// needs. Suspended tasks do not make it unready, and the per-status counts and the failed state store
// calls are there for dashboards and alerts.
func ExampleScheduler_Health() {
	scheduler := s.New()
	_ = scheduler.RegisterTask(func(ctx context.Context, inv *s.Invocation) error { return nil },
		s.Every(time.Minute), s.WithID("report"))
	_ = scheduler.Start(context.Background())
	defer scheduler.Stop(context.Background())

	health := scheduler.Health()
	fmt.Println(health.Running, health.Ready(), health.Registered, health.StoreErrors)

	// Output:
	// true true 1 0
}

// RunNow starts an existing task immediately, outside its schedule, with the window from the end of its last
// successful window to now. Pause holds a task without losing its progress, and Resume schedules it again as
// after downtime.
func ExampleScheduler_RunNow() {
	scheduler := s.New()
	ran := make(chan struct{})
	_ = scheduler.RegisterTask(func(ctx context.Context, inv *s.Invocation) error {
		fmt.Println("manual:", inv.Manual())
		close(ran)
		return nil
	}, s.Every(time.Hour), s.WithID("report"))
	_ = scheduler.Start(context.Background())
	defer scheduler.Stop(context.Background())

	if err := scheduler.RunNow(context.Background(), "report"); err != nil {
		fmt.Println(err)
	}
	<-ran

	_ = scheduler.Pause(context.Background(), "report")
	info, _ := scheduler.Task("report")
	for info.Status == s.StatusRunning { // a task paused during a run reports running until the run ends
		time.Sleep(time.Millisecond)
		info, _ = scheduler.Task("report")
	}
	fmt.Println(info.Status)
	_ = scheduler.Resume(context.Background(), "report")

	// Output:
	// manual: true
	// paused
}

// A scheduler runs tasks on schedules and gives each run the window of time it covers. Register tasks, start
// the scheduler, and stop it with a deadline.
func ExampleNew() {
	scheduler := s.New()

	err := scheduler.RegisterTask(
		func(ctx context.Context, inv *s.Invocation) error {
			w := inv.Window() // the span of time this run covers
			fmt.Println("exporting", w.Duration())
			return nil
		},
		s.Every(time.Hour),
		s.WithID("hourly-export"),
	)
	if err != nil {
		fmt.Println(err)
		return
	}

	if err := scheduler.Start(context.Background()); err != nil {
		fmt.Println(err)
		return
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fmt.Println(scheduler.Stop(stopCtx))

	// Output:
	// <nil>
}
