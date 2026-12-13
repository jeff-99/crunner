package crunner_test

import (
	"context"
	"fmt"
	"sync"
	"time"

	s "github.com/jeff-99/crunner"
)

// ScheduledTasks and Task return read-only snapshots, including the IDs of tasks registered without
// an explicit ID.
func ExampleScheduler_ScheduledTasks() {
	scheduler := s.New()
	task := func(ctx context.Context, meta s.TriggerMetadata) error { return nil }

	_ = scheduler.RegisterTask(task, s.WithIntervalSchedule(time.Minute), s.WithID("report"))
	_ = scheduler.RegisterTask(task, s.WithIntervalSchedule(time.Hour), s.WithID("cleanup"))

	for _, info := range scheduler.ScheduledTasks() {
		fmt.Println(info.ID, info.Count, info.Running)
	}

	info, found := scheduler.Task("report")
	fmt.Println(info.ID, found)

	// Output:
	// cleanup 0 false
	// report 0 false
	// report true
}

// A state store lets a task resume from its last successful window after a restart. Here a backfill is
// cut off in the middle of its fourth window; a new scheduler sharing the store continues from that window
// instead of starting over at NotBefore.
func ExampleWithStateStore() {
	store := s.NewMemoryStateStore()
	notBefore := time.Now().Add(-10 * time.Hour).Truncate(time.Hour)
	window := func(m s.TriggerMetadata) int { return int(m.TriggerWindowStart.Sub(notBefore) / time.Hour) }
	options := []s.SchedulingOption{s.WithID("import"), s.WithBackfill(), s.WithNotBefore(notBefore)}

	reached := make(chan struct{})
	first := s.New(s.WithStateStore(store))
	_ = first.Start(context.Background())
	_ = first.RegisterTask(func(ctx context.Context, m s.TriggerMetadata) error {
		if window(m) == 3 {
			close(reached)
			<-ctx.Done()
			return ctx.Err()
		}
		fmt.Println("first: window", window(m))
		return nil
	}, s.WithIntervalSchedule(time.Hour), options...)
	<-reached
	_ = first.Stop(context.Background())

	resumed := make(chan struct{})
	var once sync.Once
	second := s.New(s.WithStateStore(store))
	_ = second.Start(context.Background())
	_ = second.RegisterTask(func(ctx context.Context, m s.TriggerMetadata) error {
		once.Do(func() {
			fmt.Println("second: window", window(m))
			close(resumed)
		})
		return nil
	}, s.WithIntervalSchedule(time.Hour), options...)
	<-resumed
	_ = second.Stop(context.Background())

	// Output:
	// first: window 0
	// first: window 1
	// first: window 2
	// second: window 3
}
