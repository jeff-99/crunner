// Package crunner is an in-process task scheduler in which every run knows the span of time it is responsible
// for.
//
// A task registered with a schedule does not just fire at a time: each invocation receives a trigger window,
// [Start, End), that starts where the task's last successful window ended and ends at the next point of its
// schedule. That makes it possible to do the work for a period of time exactly once, to catch up on periods
// that were missed (backfill), to skip a run that starts too late (MaxDrift) and merge its window into the next
// one, and to resume after a restart from where the task left off.
//
// # Getting started
//
// Create a scheduler, register tasks with a schedule, start it, and stop it with a deadline:
//
//	scheduler := crunner.New()
//
//	err := scheduler.RegisterTask(
//		func(ctx context.Context, inv *crunner.Invocation) error {
//			w := inv.Window() // the span of time this run covers
//			return export(ctx, w.Start, w.End)
//		},
//		crunner.Every(time.Hour),
//		crunner.WithID("hourly-export"),
//	)
//	if err != nil {
//		log.Fatal(err)
//	}
//
//	if err := scheduler.Start(ctx); err != nil {
//		log.Fatal(err)
//	}
//	defer func() {
//		stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
//		defer cancel()
//		_ = scheduler.Stop(stopCtx)
//	}()
//
// Schedules are built with Every, Cron and At, or by implementing Schedule. Options such as WithID,
// WithMaxDrift, WithBackfill, WithRetry, WithMaxRuns and WithTags configure a task; options such as
// WithStateStore, WithLogger and WithMaxConcurrentRuns configure the scheduler.
//
// # Persistence
//
// By default a scheduler keeps each task's progress in memory, so it is lost when the process exits. A
// StateStore saves it, and a task registered again under the same ID resumes from its last successful window.
// The sqlstore package provides a store for PostgreSQL, SQL Server and SQLite.
//
// # Operating a scheduler
//
// Scheduler.ScheduledTasks and Scheduler.Task return snapshots with a TaskStatus; Scheduler.Health reports
// whether the scheduler is ready; RunNow, Pause and Resume control a task without losing its progress. Traces,
// metrics and log records are emitted through OpenTelemetry (WithTracerProvider, WithMeterProvider and
// WithLoggerProvider), and the scheduler logs through a *slog.Logger (WithLogger).
//
// # Scope
//
// crunner runs inside one process and keeps one writer per task ID. It does not coordinate several instances:
// two processes that schedule the same task ID against one store overwrite each other's progress. The guides in
// the docs directory of the repository explain the window semantics, operation, the SQL store, observability
// and testing.
//
// The module is pre-1.0 and its API may still change; the CHANGELOG and the migration guide list the changes.
package crunner
