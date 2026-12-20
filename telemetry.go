package crunner

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// instrumentationName is the OpenTelemetry instrumentation scope of everything crunner emits.
const instrumentationName = "github.com/jeff-99/crunner"

// WithTracerProvider sets the OpenTelemetry tracer provider used for run spans (default: the global one).
// crunner only uses the OpenTelemetry API: it never creates, configures, flushes or shuts down a provider.
func WithTracerProvider(tp trace.TracerProvider) SchedulerOption {
	return func(o *Scheduler) {
		if tp != nil {
			o.tracerProvider = tp
		}
	}
}

// WithMeterProvider sets the OpenTelemetry meter provider used for metrics (default: the global one).
func WithMeterProvider(mp metric.MeterProvider) SchedulerOption {
	return func(o *Scheduler) {
		if mp != nil {
			o.meterProvider = mp
		}
	}
}

// WithLoggerProvider sets the OpenTelemetry logger provider used for log records of significant scheduler
// events (default: the global one). The slog logger set with WithLogger is unaffected.
func WithLoggerProvider(lp log.LoggerProvider) SchedulerOption {
	return func(o *Scheduler) {
		if lp != nil {
			o.loggerProvider = lp
		}
	}
}

// telemetry holds the OpenTelemetry tracer, logger and instruments of one scheduler. With no-op providers
// every call is cheap, so the scheduler calls it unconditionally.
//
// Signals: a span "crunner.run" per executed attempt; counters crunner.task.runs (per invocation),
// crunner.task.retries and crunner.task.skips;
// histograms crunner.task.run.duration and crunner.task.run.drift (seconds); gauges crunner.tasks.registered,
// crunner.runs.active and crunner.runs.queued; and log records for failed runs, skips, suspensions and
// schedule failures. The task ID is a metric attribute: hosts that register unbounded
// numbers of tasks should drop it with a metric view. Tags and annotations go on spans only.
type telemetry struct {
	tracer trace.Tracer
	meter  metric.Meter
	logger log.Logger

	runs     metric.Int64Counter
	retries  metric.Int64Counter
	skips    metric.Int64Counter
	storeErr metric.Int64Counter
	duration metric.Float64Histogram
	drift    metric.Float64Histogram

	registered metric.Int64ObservableGauge
	active     metric.Int64ObservableGauge
	queued     metric.Int64ObservableGauge

	mu           sync.Mutex
	registration metric.Registration
}

func newTelemetry(tp trace.TracerProvider, mp metric.MeterProvider, lp log.LoggerProvider) *telemetry {
	if tp == nil {
		tp = otel.GetTracerProvider()
	}
	if mp == nil {
		mp = otel.GetMeterProvider()
	}
	if lp == nil {
		lp = otel.GetLoggerProvider()
	}

	t := &telemetry{
		tracer: tp.Tracer(instrumentationName),
		meter:  mp.Meter(instrumentationName),
		logger: lp.Logger(instrumentationName),
	}
	// Instrument constructors only fail for invalid names; a failed one is a no-op instrument.
	t.runs, _ = t.meter.Int64Counter("crunner.task.runs", metric.WithUnit("{run}"), metric.WithDescription("Finished invocations by outcome, counted once at their final outcome."))
	t.retries, _ = t.meter.Int64Counter("crunner.task.retries", metric.WithUnit("{retry}"), metric.WithDescription("Retries scheduled after a failed attempt."))
	t.skips, _ = t.meter.Int64Counter("crunner.task.skips", metric.WithUnit("{run}"), metric.WithDescription("Runs skipped because they started too late."))
	t.storeErr, _ = t.meter.Int64Counter("crunner.store.errors", metric.WithUnit("{error}"), metric.WithDescription("Failed state store calls by operation (load, record or delete)."))
	t.duration, _ = t.meter.Float64Histogram("crunner.task.run.duration", metric.WithUnit("s"), metric.WithDescription("Duration of task attempts."))
	t.drift, _ = t.meter.Float64Histogram("crunner.task.run.drift", metric.WithUnit("s"), metric.WithDescription("How late each invocation started after its expected trigger time, measured at its first attempt."))
	t.registered, _ = t.meter.Int64ObservableGauge("crunner.tasks.registered", metric.WithUnit("{task}"), metric.WithDescription("Registered tasks."))
	t.active, _ = t.meter.Int64ObservableGauge("crunner.runs.active", metric.WithUnit("{run}"), metric.WithDescription("Runs executing."))
	t.queued, _ = t.meter.Int64ObservableGauge("crunner.runs.queued", metric.WithUnit("{run}"), metric.WithDescription("Runs waiting for a free slot."))
	return t
}

// observe registers the gauge callback, which reads the scheduler's task snapshots at collection time.
// It is registered on Start and unregistered on Stop, so a stopped scheduler is not kept alive by a
// long-lived meter provider.
func (t *telemetry) observe(s *Scheduler) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.registration != nil {
		return
	}
	reg, err := t.meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		infos := s.ScheduledTasks()
		var active, queued int64
		for _, info := range infos {
			switch info.Status {
			case StatusRunning:
				active++
			case StatusQueued:
				queued++
			}
		}
		o.ObserveInt64(t.registered, int64(len(infos)))
		o.ObserveInt64(t.active, active)
		o.ObserveInt64(t.queued, queued)
		return nil
	}, t.registered, t.active, t.queued)
	if err != nil {
		s.log(slog.LevelWarn, "Failed to register OpenTelemetry gauge callback", slog.Any("error", err))
		return
	}
	t.registration = reg
}

func (t *telemetry) stopObserving() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.registration != nil {
		_ = t.registration.Unregister()
		t.registration = nil
	}
}

func taskAttr(id string) attribute.KeyValue { return attribute.String("crunner.task.id", id) }

// startRun starts the span of an attempt and, for an invocation's first attempt, records its drift. The returned context carries the span.
func (t *telemetry) startRun(ctx context.Context, inv *Invocation) (context.Context, trace.Span) {
	drift := inv.StartedAt().Sub(inv.ExpectedAt()).Seconds()
	attrs := []attribute.KeyValue{
		taskAttr(inv.TaskID()),
		attribute.String("crunner.invocation.id", inv.ID()),
		attribute.Int("crunner.invocation.attempt", inv.Attempt()),
		attribute.String("crunner.run.window_start", inv.Window().Start.Format(time.RFC3339Nano)),
		attribute.String("crunner.run.window_end", inv.Window().End.Format(time.RFC3339Nano)),
		attribute.String("crunner.run.expected_trigger_time", inv.ExpectedAt().Format(time.RFC3339Nano)),
		attribute.Float64("crunner.run.drift", drift),
		attribute.Int("crunner.run.count", inv.Stats().Count),
	}
	for k, v := range inv.tags {
		attrs = append(attrs, attribute.String("crunner.tag."+k, v))
	}
	ctx, span := t.tracer.Start(ctx, "crunner.run", trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(attrs...))
	if inv.Attempt() == 1 {
		t.drift.Record(ctx, drift, metric.WithAttributes(taskAttr(inv.TaskID())))
	}
	return ctx, span
}

// runAttrs are the attributes of log records about one attempt.
func runAttrs(inv *Invocation, err error) []attribute.KeyValue {
	return []attribute.KeyValue{
		taskAttr(inv.TaskID()),
		attribute.String("crunner.invocation.id", inv.ID()),
		attribute.Int("crunner.invocation.attempt", inv.Attempt()),
		attribute.String("exception.message", err.Error()),
	}
}

// endRun ends the attempt's span and records its duration. A zero retryAt means the attempt is the
// invocation's final outcome, which is then counted and, for a failure, logged; otherwise a failed attempt
// is counted as a retry and logged as a warning.
func (t *telemetry) endRun(ctx context.Context, span trace.Span, inv *Invocation, annotations map[string]string, finished time.Time, err error, retryAt time.Time) {
	for k, v := range annotations {
		span.SetAttributes(attribute.String("crunner.annotation."+k, v))
	}
	outcome := "success"
	if err != nil {
		outcome = "error"
		var opts []trace.EventOption
		var panicErr *PanicError
		if errors.As(err, &panicErr) {
			opts = append(opts, trace.WithAttributes(attribute.String("exception.stacktrace", string(panicErr.Stack))))
		}
		span.RecordError(err, opts...)
		span.SetStatus(codes.Error, err.Error())

		attrs := runAttrs(inv, err)
		if panicErr != nil {
			attrs = append(attrs, attribute.String("exception.stacktrace", string(panicErr.Stack)))
		}
		if retryAt.IsZero() {
			t.emit(ctx, log.SeverityError, "Task execution failed", attrs...)
		} else {
			attrs = append(attrs, attribute.String("crunner.retry.due", retryAt.Format(time.RFC3339Nano)))
			t.emit(ctx, log.SeverityWarn, "Task attempt failed; retrying", attrs...)
			t.retries.Add(ctx, 1, metric.WithAttributes(taskAttr(inv.TaskID())))
		}
	}
	span.End(trace.WithTimestamp(finished))

	set := metric.WithAttributes(taskAttr(inv.TaskID()), attribute.String("crunner.run.outcome", outcome))
	if retryAt.IsZero() {
		t.runs.Add(ctx, 1, set)
	}
	t.duration.Record(ctx, finished.Sub(inv.StartedAt()).Seconds(), set)
}

// recordAbandoned counts and logs the final failure of an invocation whose retry was dropped in the queue.
func (t *telemetry) recordAbandoned(ctx context.Context, inv *Invocation, err error) {
	t.runs.Add(ctx, 1, metric.WithAttributes(taskAttr(inv.TaskID()), attribute.String("crunner.run.outcome", "error")))
	t.emit(ctx, log.SeverityError, "Task execution failed", runAttrs(inv, err)...)
}

// recordStoreError counts one failed state store call.
func (t *telemetry) recordStoreError(ctx context.Context, operation string) {
	t.storeErr.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", operation)))
}

func (t *telemetry) recordSkip(ctx context.Context, inv *Invocation) {
	t.skips.Add(ctx, 1, metric.WithAttributes(taskAttr(inv.TaskID())))
	t.emit(ctx, log.SeverityWarn, "Task run skipped due to excessive drift",
		attribute.String("crunner.task.id", inv.TaskID()),
		attribute.String("crunner.run.window_start", inv.Window().Start.Format(time.RFC3339Nano)),
		attribute.String("crunner.run.window_end", inv.Window().End.Format(time.RFC3339Nano)),
		attribute.Float64("crunner.run.drift", inv.StartedAt().Sub(inv.ExpectedAt()).Seconds()))
}

func (t *telemetry) recordSuspension(ctx context.Context, inv *Invocation, failures int, err error) {
	t.emit(ctx, log.SeverityError, "Task suspended after too many consecutive failures",
		attribute.String("crunner.task.id", inv.TaskID()),
		attribute.Int("crunner.task.consecutive_failures", failures),
		attribute.String("exception.message", err.Error()))
}

func (t *telemetry) recordScheduleFailure(ctx context.Context, taskID string, err error) {
	t.emit(ctx, log.SeverityError, "Failed to get next run time from schedule",
		attribute.String("crunner.task.id", taskID), attribute.String("exception.message", err.Error()))
}

// emit sends one log record. Run events pass the run's context so the record carries its trace context.
func (t *telemetry) emit(ctx context.Context, severity log.Severity, body string, attrs ...attribute.KeyValue) {
	var r log.Record
	r.SetTimestamp(time.Now())
	r.SetSeverity(severity)
	r.SetSeverityText(severity.String())
	r.SetBody(attribute.StringValue(body))
	r.AddAttributes(attrs...)
	t.logger.Emit(ctx, r)
}
