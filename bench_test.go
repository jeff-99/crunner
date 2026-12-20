package crunner_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/jeff-99/crunner"
)

// slowStore adds a fixed latency to every Record, to show that saving results on the scheduler's main loop
// bounds throughput by the store's latency.
type slowStore struct {
	*s.MemoryStateStore
	latency time.Duration
}

func (c slowStore) Record(ctx context.Context, state s.TaskState, run s.InvocationRecord) error {
	time.Sleep(c.latency)
	return c.MemoryStateStore.Record(ctx, state, run)
}

// benchmarkRound measures how long one scheduler takes to run n tasks that all become due at the same
// instant: from that instant until the last task has finished. The result is reported per run, and as the
// longest time a run started after it was due.
func benchmarkRound(b *testing.B, n int, opts ...s.SchedulerOption) {
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		sch := s.New(opts...)
		if err := sch.Start(context.Background()); err != nil {
			b.Fatal(err)
		}
		var done sync.WaitGroup
		done.Add(n)
		var maxLate atomic.Int64
		due := time.Now().Add(time.Duration(n/10+200) * time.Millisecond)
		for t := 0; t < n; t++ {
			err := sch.RegisterTask(func(ctx context.Context, inv *s.Invocation) error {
				late := int64(inv.StartedAt().Sub(inv.ExpectedAt()))
				for {
					cur := maxLate.Load()
					if late <= cur || maxLate.CompareAndSwap(cur, late) {
						break
					}
				}
				done.Done()
				return nil
			}, s.At(due), s.WithID(fmt.Sprintf("task-%d", t)), s.WithMaxDrift(time.Hour))
			if err != nil {
				b.Fatal(err)
			}
		}
		time.Sleep(time.Until(due))
		b.StartTimer()
		started := time.Now()
		done.Wait()
		elapsed := time.Since(started)
		b.StopTimer()

		b.ReportMetric(float64(elapsed)/float64(n), "ns/run")
		b.ReportMetric(float64(time.Duration(maxLate.Load()))/float64(time.Millisecond), "max-late-ms")
		if err := sch.Stop(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRoundOfDueTasks(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprintf("tasks=%d", n), func(b *testing.B) {
			benchmarkRound(b, n)
		})
	}
}

func BenchmarkRoundOfDueTasksWithASlowStore(b *testing.B) {
	for _, latency := range []time.Duration{time.Millisecond, 5 * time.Millisecond} {
		b.Run(fmt.Sprintf("latency=%s/tasks=200", latency), func(b *testing.B) {
			benchmarkRound(b, 200, s.WithStateStore(slowStore{s.NewMemoryStateStore(), latency}))
		})
	}
}
