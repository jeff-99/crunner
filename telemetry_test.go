package crunner_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/log/logtest"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	s "github.com/jeff-99/crunner"
)

const scopeName = "github.com/jeff-99/crunner"

// otelHarness collects spans, metrics and log records in memory, synchronously, so it works inside synctest.
type otelHarness struct {
	spans  *tracetest.SpanRecorder
	tp     *sdktrace.TracerProvider
	reader *sdkmetric.ManualReader
	mp     *sdkmetric.MeterProvider
	logs   *logtest.Recorder
}

func newOtel() *otelHarness {
	spans := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	return &otelHarness{
		spans:  spans,
		tp:     sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)),
		reader: reader,
		mp:     sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
		logs:   logtest.NewRecorder(),
	}
}

func (h *otelHarness) options(extra ...s.SchedulerOption) []s.SchedulerOption {
	return append([]s.SchedulerOption{s.WithTracerProvider(h.tp), s.WithMeterProvider(h.mp), s.WithLoggerProvider(h.logs)}, extra...)
}

func (h *otelHarness) metrics(t *testing.T) metricdata.ResourceMetrics {
	t.Helper()
	var rm metricdata.ResourceMetrics
	assert.NoError(t, h.reader.Collect(context.Background(), &rm))
	return rm
}

func (h *otelHarness) logRecords() []logtest.Record {
	var out []logtest.Record
	for _, rs := range h.logs.Result() {
		out = append(out, rs...)
	}
	return out
}

func (h *otelHarness) ended(name string) []sdktrace.ReadOnlySpan {
	var out []sdktrace.ReadOnlySpan
	for _, sp := range h.spans.Ended() {
		if sp.Name() == name {
			out = append(out, sp)
		}
	}
	return out
}

func attrMap(kvs []attribute.KeyValue) map[string]string {
	m := map[string]string{}
	for _, kv := range kvs {
		m[string(kv.Key)] = kv.Value.Emit()
	}
	return m
}

func findMetric(rm metricdata.ResourceMetrics, name string) (metricdata.Metrics, bool) {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return metricdata.Metrics{}, false
}

func hasAttrs(set attribute.Set, want map[string]string) bool {
	for k, v := range want {
		got, ok := set.Value(attribute.Key(k))
		if !ok || got.Emit() != v {
			return false
		}
	}
	return true
}

func counterValue(rm metricdata.ResourceMetrics, name string, want map[string]string) int64 {
	m, ok := findMetric(rm, name)
	if !ok {
		return 0
	}
	var total int64
	for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
		if hasAttrs(dp.Attributes, want) {
			total += dp.Value
		}
	}
	return total
}

func gaugeValue(rm metricdata.ResourceMetrics, name string) (int64, bool) {
	m, ok := findMetric(rm, name)
	if !ok {
		return 0, false
	}
	dps := m.Data.(metricdata.Gauge[int64]).DataPoints
	if len(dps) == 0 {
		return 0, false
	}
	return dps[0].Value, true
}

func histogramFor(rm metricdata.ResourceMetrics, name string, want map[string]string) (count uint64, sum float64) {
	m, ok := findMetric(rm, name)
	if !ok {
		return 0, 0
	}
	for _, dp := range m.Data.(metricdata.Histogram[float64]).DataPoints {
		if hasAttrs(dp.Attributes, want) {
			count += dp.Count
			sum += dp.Sum
		}
	}
	return
}

func TestRunSpanCarriesTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		t0 := time.Now()
		sch := start(t, h.options()...)
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("export"),
			s.WithTags(map[string]string{"tenant_id": "t1"}))
		time.Sleep(11 * time.Second)
		synctest.Wait()

		spans := h.ended("crunner.run")
		if assert.Len(t, spans, 1) {
			sp := spans[0]
			assert.Equal(t, scopeName, sp.InstrumentationScope().Name)
			assert.Equal(t, trace.SpanKindInternal, sp.SpanKind())
			assert.Equal(t, codes.Unset, sp.Status().Code)
			a := attrMap(sp.Attributes())
			assert.Equal(t, "export", a["crunner.task.id"])
			assert.Equal(t, t0.Format(time.RFC3339Nano), a["crunner.run.window_start"])
			assert.Equal(t, t0.Add(10*time.Second).Format(time.RFC3339Nano), a["crunner.run.window_end"])
			assert.Equal(t, t0.Add(10*time.Second).Format(time.RFC3339Nano), a["crunner.run.expected_trigger_time"])
			assert.Equal(t, "0", a["crunner.run.drift"])
			assert.Equal(t, "0", a["crunner.run.count"])
			assert.Equal(t, "t1", a["crunner.tag.tenant_id"])
			assert.False(t, sp.Parent().IsValid(), "a new root span")
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestTaskSpansNestUnderTheRunSpan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		sch := start(t, h.options()...)
		mustRegister(t, sch, s.SimpleTask(func(ctx context.Context) error {
			_, child := h.tp.Tracer("task").Start(ctx, "child")
			child.End()
			return nil
		}), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()

		run, child := h.ended("crunner.run"), h.ended("child")
		if assert.Len(t, run, 1) && assert.Len(t, child, 1) {
			assert.Equal(t, run[0].SpanContext().SpanID(), child[0].Parent().SpanID())
			assert.Equal(t, run[0].SpanContext().TraceID(), child[0].SpanContext().TraceID())
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunSpanIsChildOfTheStartContextSpan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		ctx, parent := h.tp.Tracer("host").Start(t.Context(), "host")
		sch := s.New(h.options()...)
		assert.NoError(t, sch.Start(ctx))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()
		spans := h.ended("crunner.run")
		if assert.Len(t, spans, 1) {
			assert.Equal(t, parent.SpanContext().SpanID(), spans[0].Parent().SpanID())
		}
		assert.NoError(t, sch.Stop(context.Background()))
		parent.End()
	})
}

func TestFailedAndPanickedRunsMarkTheSpan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		var n atomic.Int32
		sch := start(t, h.options()...)
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			inv.Annotate("export_id", "x-1")
			if n.Add(1) == 1 {
				return errors.New("boom")
			}
			panic("kaboom")
		}, every(10*time.Second), s.WithID("t"))
		time.Sleep(25 * time.Second)
		synctest.Wait()

		spans := h.ended("crunner.run")
		if assert.GreaterOrEqual(t, len(spans), 2) {
			assert.Equal(t, codes.Error, spans[0].Status().Code)
			assert.Equal(t, "boom", spans[0].Status().Description)
			assert.Equal(t, "exception", spans[0].Events()[0].Name)
			assert.Equal(t, "x-1", attrMap(spans[0].Attributes())["crunner.annotation.export_id"], "annotations are kept on failure")

			assert.Equal(t, codes.Error, spans[1].Status().Code)
			ev := attrMap(spans[1].Events()[0].Attributes)
			assert.Contains(t, ev["exception.message"], "kaboom")
			assert.NotEmpty(t, ev["exception.stacktrace"])
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestSkippedRunsHaveNoSpanButAreCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		sch := start(t, h.options(s.WithMaxConcurrentRuns(1))...)
		var gate atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if gate.Add(1) == 1 {
				time.Sleep(20 * time.Second)
			}
			return nil
		}, every(5*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(3*time.Second))

		time.Sleep(26 * time.Second)
		synctest.Wait()
		for _, sp := range h.ended("crunner.run") {
			assert.NotEqual(t, "t", attrMap(sp.Attributes())["crunner.task.id"], "no span for the skipped run")
		}
		rm := h.metrics(t)
		assert.Equal(t, int64(1), counterValue(rm, "crunner.task.skips", map[string]string{"crunner.task.id": "t"}))
		assert.Equal(t, int64(0), counterValue(rm, "crunner.task.runs", map[string]string{"crunner.task.id": "t"}))

		var skipLog *logtest.Record
		for _, r := range h.logRecords() {
			r := r
			if r.Severity == log.SeverityWarn {
				skipLog = &r
			}
		}
		if assert.NotNil(t, skipLog) {
			a := attrMap(skipLog.Attributes)
			assert.Equal(t, "t", a["crunner.task.id"])
			assert.NotEmpty(t, a["crunner.run.window_start"])
			assert.Equal(t, "15", a["crunner.run.drift"])
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRunMetrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		sch := start(t, h.options(s.WithMaxConcurrentRuns(1))...)
		var gate atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if gate.Add(1) == 1 {
				time.Sleep(7 * time.Second)
			}
			return nil
		}, every(5*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		var n atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			time.Sleep(3 * time.Second)
			if n.Add(1) == 2 {
				return errors.New("boom")
			}
			return nil
		}, every(10*time.Second), s.WithID("t"), s.WithMaxDrift(time.Hour), s.WithTags(map[string]string{"tenant_id": "t1"}))

		// The gate holds the slot until 12s: t's first run is due at 10s, starts 2s late and takes 3s.
		time.Sleep(16 * time.Second)
		synctest.Wait()
		rm := h.metrics(t)
		count, sum := histogramFor(rm, "crunner.task.run.drift", map[string]string{"crunner.task.id": "t"})
		assert.Equal(t, uint64(1), count)
		assert.Equal(t, 2.0, sum)
		count, sum = histogramFor(rm, "crunner.task.run.duration", map[string]string{"crunner.task.id": "t"})
		assert.Equal(t, uint64(1), count)
		assert.Equal(t, 3.0, sum)
		assert.Equal(t, int64(1), counterValue(rm, "crunner.task.runs", map[string]string{"crunner.task.id": "t", "crunner.run.outcome": "success"}))

		time.Sleep(10 * time.Second)
		synctest.Wait()
		rm = h.metrics(t)
		assert.Equal(t, int64(1), counterValue(rm, "crunner.task.runs", map[string]string{"crunner.task.id": "t", "crunner.run.outcome": "error"}))

		for _, sm := range rm.ScopeMetrics {
			assert.Equal(t, scopeName, sm.Scope.Name)
			for _, m := range sm.Metrics {
				assert.True(t, strings.HasPrefix(m.Name, "crunner."), m.Name)
				switch d := m.Data.(type) {
				case metricdata.Sum[int64]:
					for _, dp := range d.DataPoints {
						assert.False(t, hasAttrs(dp.Attributes, map[string]string{"tenant_id": "t1"}))
						_, ok := dp.Attributes.Value("crunner.tag.tenant_id")
						assert.False(t, ok, "tags are never metric attributes")
					}
				}
			}
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestStateGaugesAndUnregistrationOnStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		sch := start(t, h.options(s.WithMaxConcurrentRuns(1))...)
		var gate atomic.Int32
		mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
			if gate.Add(1) == 1 {
				time.Sleep(20 * time.Second)
			}
			return nil
		}, every(5*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(time.Hour))

		time.Sleep(15 * time.Second)
		synctest.Wait()
		rm := h.metrics(t)
		reg, _ := gaugeValue(rm, "crunner.tasks.registered")
		active, _ := gaugeValue(rm, "crunner.runs.active")
		queued, _ := gaugeValue(rm, "crunner.runs.queued")
		assert.Equal(t, int64(2), reg)
		assert.Equal(t, int64(1), active)
		assert.Equal(t, int64(1), queued)

		assert.NoError(t, sch.Stop(context.Background()))
		rm = h.metrics(t)
		_, ok := gaugeValue(rm, "crunner.tasks.registered")
		assert.False(t, ok, "the callback is unregistered on Stop")

		assert.NoError(t, sch.Start(t.Context()))
		synctest.Wait()
		_, ok = gaugeValue(h.metrics(t), "crunner.tasks.registered")
		assert.True(t, ok, "and registered again on Start")
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

type failingSchedule struct{}

func (failingSchedule) Next(ctx context.Context, start time.Time, last *time.Time) (time.Time, error) {
	return time.Time{}, errors.New("schedule broke")
}

func TestLogRecordsForSignificantEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		sch := start(t, h.options(s.WithMaxConsecutiveFailures(1))...)
		mustRegister(t, sch, failTask(newWindowLog()), every(10*time.Second), s.WithID("bad"))
		mustRegister(t, sch, okTask(newWindowLog()), every(3*time.Second), s.WithID("good"))
		mustRegister(t, sch, okTask(newWindowLog()), failingSchedule{}, s.WithID("broken"))
		time.Sleep(12 * time.Second)
		synctest.Wait()

		bySeverityAndBody := map[string]logtest.Record{}
		for _, r := range h.logRecords() {
			bySeverityAndBody[r.Severity.String()+"|"+r.Body.Emit()] = r
		}

		failed, ok := bySeverityAndBody["ERROR|Task execution failed"]
		if assert.True(t, ok) {
			a := attrMap(failed.Attributes)
			assert.Equal(t, "bad", a["crunner.task.id"])
			assert.Equal(t, "boom", a["exception.message"])
			runSpans := h.ended("crunner.run")
			var badSpan sdktrace.ReadOnlySpan
			for _, sp := range runSpans {
				if attrMap(sp.Attributes())["crunner.task.id"] == "bad" {
					badSpan = sp
				}
			}
			if assert.NotNil(t, badSpan) {
				sc := trace.SpanContextFromContext(failed.Context)
				assert.Equal(t, badSpan.SpanContext().SpanID(), sc.SpanID(), "correlated with the run's span")
				assert.Equal(t, badSpan.SpanContext().TraceID(), sc.TraceID())
			}
		}

		suspended, ok := bySeverityAndBody["ERROR|Task suspended after too many consecutive failures"]
		if assert.True(t, ok) {
			a := attrMap(suspended.Attributes)
			assert.Equal(t, "bad", a["crunner.task.id"])
			assert.Equal(t, "1", a["crunner.task.consecutive_failures"])
			assert.Equal(t, "boom", a["exception.message"])
		}

		broken, ok := bySeverityAndBody["ERROR|Failed to get next run time from schedule"]
		if assert.True(t, ok) {
			assert.Equal(t, "broken", attrMap(broken.Attributes)["crunner.task.id"])
		}

		for _, r := range h.logRecords() {
			assert.NotEqual(t, "Task summary", r.Body.Emit(), "no periodic summary records")
			assert.NotEqual(t, log.SeverityInfo, r.Severity, "no info-severity records")
		}
		for scope := range h.logs.Result() {
			assert.Equal(t, scopeName, scope.Name)
		}
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

// lockedBuffer is a bytes.Buffer that several goroutines may write to.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func logMessages(t *testing.T, buf *lockedBuffer) []string {
	var msgs []string
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		assert.NoError(t, json.Unmarshal([]byte(line), &m))
		task, _ := m["task"].(string)
		msgs = append(msgs, m["level"].(string)+"|"+m["msg"].(string)+"|"+task)
	}
	sort.Strings(msgs)
	return msgs
}

func TestTelemetryDoesNotChangeBehaviour(t *testing.T) {
	run := func(withProviders bool) (runs []windowRun, logs []string) {
		synctest.Test(t, func(t *testing.T) {
			var buf lockedBuffer
			w := newWindowLog()
			opts := []s.SchedulerOption{s.WithLogger(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: s.LevelTrace}))), s.WithMaxConcurrentRuns(1)}
			if withProviders {
				opts = append(opts, newOtel().options()...)
			}
			sch := start(t, opts...)
			var gate atomic.Int32
			mustRegister(t, sch, func(ctx context.Context, inv *s.Invocation) error {
				if gate.Add(1) == 1 {
					time.Sleep(14 * time.Second)
				}
				return nil
			}, every(5*time.Second), s.WithID("gate"), s.WithPriority(100), s.WithMaxDrift(time.Hour))
			mustRegister(t, sch, failFirst(w, 1, nil), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(2*time.Second))
			time.Sleep(45 * time.Second)
			synctest.Wait()
			assert.NoError(t, sch.Stop(context.Background()))
			runs, logs = w.runs(), logMessages(t, &buf)
		})
		return
	}
	plainRuns, plainLogs := run(false)
	otelRuns, otelLogs := run(true)
	assert.Equal(t, plainRuns, otelRuns)
	assert.Equal(t, plainLogs, otelLogs, "application log records are unchanged")
	assert.NotEmpty(t, plainRuns)
}

func TestProvidersAreNotShutDownOrReplaced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		tpBefore, mpBefore := otel.GetTracerProvider(), otel.GetMeterProvider()
		sch := start(t, h.options()...)
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()
		assert.NoError(t, sch.Stop(context.Background()))

		var rm metricdata.ResourceMetrics
		assert.NoError(t, h.reader.Collect(context.Background(), &rm), "the meter provider is still usable")
		_, span := h.tp.Tracer("after").Start(context.Background(), "after-stop")
		span.End()
		assert.Len(t, h.ended("after-stop"), 1, "the tracer provider is still usable")
		assert.Same(t, tpBefore, otel.GetTracerProvider())
		assert.Same(t, mpBefore, otel.GetMeterProvider())
	})
}

func TestSignalsAreIndependent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		sch := start(t, s.WithMeterProvider(h.mp))
		mustRegister(t, sch, okTask(newWindowLog()), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()
		assert.Equal(t, int64(1), counterValue(h.metrics(t), "crunner.task.runs", map[string]string{"crunner.task.id": "t"}))
		assert.Empty(t, h.spans.Ended())
		assert.Empty(t, h.logRecords())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestNothingConfiguredIsHarmless(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWindowLog()
		sch := start(t)
		mustRegister(t, sch, okTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()
		assert.Len(t, w.runs(), 1)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

const globalProvidersChild = "CRUNNER_GLOBAL_PROVIDERS_CHILD"

// The OpenTelemetry globals delegate to the first provider ever set in a process, so a test that installs
// them cannot run twice, or after another test that installed them. It runs in its own process: the parent
// re-executes the test binary for this test only and checks that the child passed, which makes the test
// repeatable (-count above 1) and independent of the other tests.
func TestGlobalProvidersAreTheDefault(t *testing.T) {
	if os.Getenv(globalProvidersChild) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestGlobalProvidersAreTheDefault$", "-test.v")
		cmd.Env = append(os.Environ(), globalProvidersChild+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("the child process failed: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "--- PASS: TestGlobalProvidersAreTheDefault") {
			t.Fatalf("the child process did not run the test:\n%s", out)
		}
		return
	}
	globalProvidersAreTheDefault(t)
}

func globalProvidersAreTheDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		w := newWindowLog()
		sch := s.New() // created before the application installs its providers
		otel.SetTracerProvider(h.tp)
		otel.SetMeterProvider(h.mp)
		otel.SetLoggerProvider(h.logs)

		assert.NoError(t, sch.Start(t.Context()))
		mustRegister(t, sch, failTask(w), every(10*time.Second), s.WithID("t"))
		time.Sleep(11 * time.Second)
		synctest.Wait()

		assert.Len(t, h.ended("crunner.run"), 1)
		assert.Equal(t, int64(1), counterValue(h.metrics(t), "crunner.task.runs", map[string]string{"crunner.task.id": "t"}))
		assert.NotEmpty(t, h.logRecords())
		assert.NoError(t, sch.Stop(context.Background()))
	})
}

func TestRetriesAreObservable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newOtel()
		sch := start(t, h.options()...)
		l := newAttemptLog()
		mustRegister(t, sch, failTimes(l, 2, errors.New("boom")), every(10*time.Second), s.WithID("t"), s.WithMaxDrift(5*time.Second),
			s.WithRetry(s.RetryPolicy{MaxRetries: 2, InitialDelay: time.Second}))
		time.Sleep(14 * time.Second)
		synctest.Wait()

		spans := h.ended("crunner.run")
		if assert.Len(t, spans, 3, "span per attempt") {
			first, last := attrMap(spans[0].Attributes()), attrMap(spans[2].Attributes())
			assert.Equal(t, first["crunner.invocation.id"], last["crunner.invocation.id"])
			assert.NotEmpty(t, first["crunner.invocation.id"])
			assert.Equal(t, "1", first["crunner.invocation.attempt"])
			assert.Equal(t, "3", last["crunner.invocation.attempt"])
			assert.Equal(t, codes.Error, spans[0].Status().Code)
			assert.Equal(t, codes.Unset, spans[2].Status().Code)
		}

		rm := h.metrics(t)
		task := map[string]string{"crunner.task.id": "t"}
		assert.Equal(t, int64(2), counterValue(rm, "crunner.task.retries", task))
		assert.Equal(t, int64(1), counterValue(rm, "crunner.task.runs", map[string]string{"crunner.task.id": "t", "crunner.run.outcome": "success"}))
		assert.Equal(t, int64(0), counterValue(rm, "crunner.task.runs", map[string]string{"crunner.task.id": "t", "crunner.run.outcome": "error"}))
		count, _ := histogramFor(rm, "crunner.task.run.duration", task)
		assert.Equal(t, uint64(3), count)
		count, _ = histogramFor(rm, "crunner.task.run.drift", task)
		assert.Equal(t, uint64(1), count)

		warns, errs := 0, 0
		for _, r := range h.logRecords() {
			switch r.Severity {
			case log.SeverityWarn:
				a := attrMap(r.Attributes)
				if a["crunner.invocation.attempt"] != "" {
					warns++
					assert.Equal(t, "boom", a["exception.message"])
					assert.NotEmpty(t, a["crunner.retry.due"])
				}
			case log.SeverityError:
				errs++
			}
		}
		assert.Equal(t, 2, warns)
		assert.Equal(t, 0, errs)
		assert.NoError(t, sch.Stop(context.Background()))
	})
}
