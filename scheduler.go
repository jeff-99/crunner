package crunner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/debug"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// maxBoost caps the fairness boost added to a task's priority.
const maxBoost = 5

// backfillRetryDelay is how long after a failed run a backfilling task retries the same window.
const backfillRetryDelay = 500 * time.Millisecond

const (
	stateIdle int32 = iota
	stateRunning
	stateStopping
)

// SchedulerOption configures a scheduler; see New.
type SchedulerOption func(*Scheduler)

// LevelTrace is the log level of the scheduler's most verbose internal messages, below debug.
// Set it as the handler's minimum level to see them.
const LevelTrace = slog.Level(-8)

// WithLogger sets the logger of the scheduler. A nil logger, like no logger at all, discards all output.
//
// Info and above report changes of state, so their volume does not depend on how often tasks run: the
// scheduler starting and stopping, tasks being registered, replaced, removed or completed, a backfill
// starting and catching up, and a task starting to fail, recovering or being suspended, or starting to be
// skipped for drift and running again. Warnings and errors mark what needs attention (a task that
// started failing, a suspension, a panic, a failing schedule or state store). Individual runs, repeated
// failures and repeated skips log at debug, and the scheduler's internals at LevelTrace.
//
// Breaking change: this used to take a zerolog.Logger. Wrap a zerolog logger with an existing
// slog-to-zerolog handler bridge and pass slog.New(handler). Durations are logged with slog.Duration,
// not as zerolog's numeric milliseconds.
func WithLogger(logger *slog.Logger) SchedulerOption {
	return func(o *Scheduler) {
		if logger == nil {
			logger = discardLogger()
		}
		o.logger = logger
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func (s *Scheduler) log(level slog.Level, msg string, attrs ...slog.Attr) {
	s.logger.LogAttrs(context.Background(), level, msg, attrs...)
}

func (s *Scheduler) trace(msg string, attrs ...slog.Attr) {
	if s.logger.Enabled(context.Background(), LevelTrace) {
		s.logger.LogAttrs(context.Background(), LevelTrace, msg, attrs...)
	}
}

// WithTaskTimeout sets the default timeout of every run (default 30 days). A task's own WithTimeout
// overrides it. A value <= 0 disables the timeout: runs are then only cancelled when the scheduler stops.
func WithTaskTimeout(d time.Duration) SchedulerOption {
	return func(o *Scheduler) {
		o.taskTimeout = d
	}
}

// WithScheduleTimeout bounds each Schedule.Next call (default 1 minute). A value <= 0 disables the
// timeout: the call's context is then only cancelled when the scheduler stops.
func WithScheduleTimeout(d time.Duration) SchedulerOption {
	return func(o *Scheduler) {
		o.scheduleTimeout = d
	}
}

// WithQueueSize sets the buffer size of the scheduler's internal queues (default 100). Values below 1
// are clamped to 1.
func WithQueueSize(n int) SchedulerOption {
	return func(o *Scheduler) {
		o.queueSize = n
	}
}

// WithMaxConcurrentRuns limits how many task runs execute at the same time across the whole scheduler.
// Runs that are due while every slot is taken wait in a ready queue and start, highest-ranked first (see
// WithPriority), as slots become free; time spent waiting counts as drift. A run holds its slot until
// its success or error callback has returned. Skip and removed callbacks never hold a slot. A value <= 0
// (the default) means no limit.
func WithMaxConcurrentRuns(n int) SchedulerOption {
	return func(o *Scheduler) {
		o.maxConcurrentRuns = n
	}
}

// WithMaxConsecutiveFailures sets how many runs of a task may fail in a row before the scheduler suspends
// it (default 10). A run that returns an error, panics or is cancelled is a failure; a successful run
// resets the count and a run skipped for drift neither counts nor resets it. A suspended task stays
// registered but is not scheduled again, not even after Stop and Start, until it is registered again under
// the same ID, which resumes it from its last successful window (see WithSuspendCallback). Zero disables
// suspension and a negative value is treated as zero.
func WithMaxConsecutiveFailures(n int) SchedulerOption {
	return func(o *Scheduler) {
		o.maxConsecutiveFailures = n
	}
}

// WithSuspendCallback sets a callback called once when a task is suspended after too many consecutive
// failures (see WithMaxConsecutiveFailures), with the invocation that failed last and its error. It runs asynchronously, never blocks scheduling, and Stop waits for it.
func WithSuspendCallback(f SuspendCallback) SchedulerOption {
	return func(o *Scheduler) {
		o.onSuspend = f
	}
}

// WithStateStore sets the store that saves task progress and receives run records (default: an in-memory
// store, see NewMemoryStateStore). A task's state is loaded when it is first scheduled, and saved after
// every run and skip. Store calls happen on the scheduler's main loop, bounded by the schedule timeout:
// a store must be fast and respect its context. A nil store keeps the default.
func WithStateStore(store StateStore) SchedulerOption {
	return func(o *Scheduler) {
		if store != nil {
			o.stateStore = store
		}
	}
}

type (
	// SuccessCallback is called after a run that returned nil.
	SuccessCallback func(ctx context.Context, inv InvocationInfo)
	// ErrorCallback is called after an invocation whose final attempt returned an error or panicked, with
	// that error. It is not called for attempts that are retried. When a retry is dropped while waiting for a
	// free slot, it is called asynchronously with the scheduler's context and the last executed attempt.
	ErrorCallback func(ctx context.Context, inv InvocationInfo, err error)
	// SkipCallback is called when a run is skipped for drift. inv describes the skipped run: its trigger
	// window, its expected time and, as StartedAt, the moment the skip was decided.
	SkipCallback func(ctx context.Context, inv InvocationInfo)
	// SuspendCallback is called when a task is suspended; see WithSuspendCallback. inv describes the run that
	// failed last.
	SuspendCallback func(ctx context.Context, inv InvocationInfo, err error)
	// RemovedCallback is called when a task is removed or replaced and will therefore never run again.
	RemovedCallback func(ctx context.Context)
	// CompletedCallback is called when the scheduler completes a task because it reached a run limit; see
	// WithCompletedCallback. info is a snapshot of the task taken at completion.
	CompletedCallback func(ctx context.Context, info TaskInfo, reason CompletionReason)
)

// CompletionReason is why the scheduler completed a task.
type CompletionReason int

const (
	// CompletedMaxRuns means the task's run count reached its maximum (see WithMaxRuns).
	CompletedMaxRuns CompletionReason = iota
	// CompletedNotAfter means the task's next window would end after its NotAfter time (see WithNotAfter).
	CompletedNotAfter
	// CompletedScheduleExhausted means the task's schedule returned ErrNoMoreRuns, for example At.
	CompletedScheduleExhausted
)

// String returns a short description of the reason, such as "max runs".
func (r CompletionReason) String() string {
	switch r {
	case CompletedMaxRuns:
		return "max runs"
	case CompletedNotAfter:
		return "not after"
	case CompletedScheduleExhausted:
		return "schedule exhausted"
	}
	return fmt.Sprintf("CompletionReason(%d)", int(r))
}

// schedulingOptions is a task's configuration, built by RegisterTask by applying its SchedulingOption values.
type schedulingOptions struct {
	MaxDrift  time.Duration
	NotAfter  *time.Time
	NotBefore *time.Time
	Backfill  bool
	// MaxRuns completes the task once its persisted run count reaches it; nil means no limit. See WithMaxRuns.
	MaxRuns *int

	ID string
	// Callbacks are nil when not set.
	OnSuccess   SuccessCallback
	OnError     ErrorCallback
	OnSkip      SkipCallback
	OnRemoved   RemovedCallback
	OnCompleted CompletedCallback

	// Timeout overrides the scheduler's task timeout for this task; nil inherits it.
	Timeout *time.Duration

	// Tags are labels fixed at registration, such as a tenant ID; see WithTags.
	Tags map[string]string

	// Priority ranks this task's runs while they wait for a free slot (default 0, higher runs first).
	Priority int

	// Retry is the task's retry policy; nil means every invocation has exactly one attempt. See WithRetry.
	Retry *RetryPolicy
}

// SchedulingOption configures a task at registration; see RegisterTask. An option that is given an invalid
// value makes RegisterTask fail with ErrInvalidOption.
type SchedulingOption func(*schedulingOptions) error

func defaultSchedulingOptions() schedulingOptions {
	return schedulingOptions{
		MaxDrift: 30 * time.Second,
		Backfill: false,
	}
}

// WithMaxDrift sets how late a run may start relative to its expected trigger time, the end of its
// window (default 30s). A later run is skipped: it is not executed, the skip callback
// (WithSkipCallback) is called once, and its window is merged into the next run's window, which fires at
// the schedule's next point after now. Drift includes time spent waiting for the task's own previous
// run, so a task whose runs overrun its interval by more than MaxDrift is skipped now and then; raise
// MaxDrift for tasks that may overrun. For long intervals (e.g. a daily cron) a skipped run's work waits
// up to one interval.
//
// MaxDrift is also how a task chooses what happens when a run is still executing at its next trigger.
// To tolerate a short overrun, use a generous MaxDrift: the next run then starts as soon as the previous
// one returns. To skip instead ("skip if busy"), use a small MaxDrift such as 1s: an overrun beyond it
// skips the late run and merges its window into the next one. Register WithSkipCallback to be told, or
// leave it out to skip silently. Avoid values close to 0, because ordinary timer jitter would then skip
// runs that were not overrunning. A value of 0 is valid and skips every run that starts even a nanosecond
// late.
func WithMaxDrift(d time.Duration) SchedulingOption {
	return func(o *schedulingOptions) error {
		if d < 0 {
			return fmt.Errorf("maxDrift must be >= 0, got %s", d)
		}
		o.MaxDrift = d
		return nil
	}
}

// WithNotAfter completes the task instead of running a window that ends after t; a window ending exactly
// at t still runs. It also bounds backfill. A window merged forward by a drift skip, a failed run or an
// outage that ends after t is not run either, so the part of it before t is dropped. A run that has
// already started is not cancelled. Completion keeps the task's saved state and run log (see
// WithCompletedCallback), and registering the same ID again completes it again without running it, for
// as long as the saved state and options still reach a limit.
func WithNotAfter(t time.Time) SchedulingOption {
	return func(o *schedulingOptions) error {
		o.NotAfter = &t
		return nil
	}
}

// WithMaxRuns completes the task once it has run n times, counting successful and failed runs but not runs
// skipped for drift. The count is the persisted one (see TaskState.Count), so the limit holds across restarts and
// re-registrations; raising n on re-registration continues the task from its saved state. A failed run
// counts, including each backfill retry of the same window. n must be positive. Completion keeps the
// task's saved state and run log, and calls the completed callback (see WithCompletedCallback), not the
// removed callback.
func WithMaxRuns(n int) SchedulingOption {
	return func(o *schedulingOptions) error {
		if n <= 0 {
			return fmt.Errorf("maxRuns must be > 0, got %d", n)
		}
		o.MaxRuns = &n
		return nil
	}
}

// WithNotBefore sets the start of the task's first window for backfill (see WithBackfill). Without backfill
// it only bounds WithNotAfter, which must be after it.
func WithNotBefore(t time.Time) SchedulingOption {
	return func(o *schedulingOptions) error {
		o.NotBefore = &t
		return nil
	}
}

// WithBackfill (with WithNotBefore) makes the task run immediately for every window from NotBefore until
// a window ends in the future. A backfill run that fails is retried for the same window 500 ms later, until
// it succeeds, so a window that always fails keeps the backfill retrying on that window.
func WithBackfill() SchedulingOption {
	return func(so *schedulingOptions) error {
		so.Backfill = true
		return nil
	}
}

// WithID sets the task's ID. Registering another task with the same ID replaces it, and saved state is
// keyed by it, so use a stable ID for a task that must resume after a restart. Without this option, or
// with an empty ID, RegisterTask generates a random ID; find it with ScheduledTasks.
func WithID(id string) SchedulingOption {
	return func(o *schedulingOptions) error {
		o.ID = id
		return nil
	}
}

// WithSuccessCallback sets a callback called after each invocation whose final attempt returned nil, on
// the task's goroutine, before the task is scheduled again. A nil f is rejected with ErrInvalidOption.
func WithSuccessCallback(f SuccessCallback) SchedulingOption {
	return func(o *schedulingOptions) error {
		if f == nil {
			return errors.New("success callback must not be nil")
		}
		o.OnSuccess = f
		return nil
	}
}

// WithErrorCallback sets a callback called after each invocation whose final attempt failed or panicked,
// with its error (see ErrorCallback). A nil f is rejected with ErrInvalidOption.
func WithErrorCallback(f ErrorCallback) SchedulingOption {
	return func(o *schedulingOptions) error {
		if f == nil {
			return errors.New("error callback must not be nil")
		}
		o.OnError = f
		return nil
	}
}

// WithTimeout sets this task's run timeout, overriding the scheduler's WithTaskTimeout.
// A value <= 0 disables the timeout for this task.
func WithTimeout(d time.Duration) SchedulingOption {
	return func(o *schedulingOptions) error {
		o.Timeout = &d
		return nil
	}
}

// WithTags labels the task with key-value pairs, such as a tenant or customer ID. The tags are copied at
// registration and are visible to the task and its callbacks (Invocation.Tag), in TaskInfo, and to the
// state store (TaskState.Tags and InvocationRecord.Tags). A task that replaces another brings its own tags.
func WithTags(tags map[string]string) SchedulingOption {
	return func(o *schedulingOptions) error {
		o.Tags = maps.Clone(tags)
		return nil
	}
}

// WithPriority sets the priority of this task's runs when they wait for a free slot because the scheduler
// was created with WithMaxConcurrentRuns (default 0, higher starts first, negative values are allowed).
// To keep low-priority tasks from starving, each consecutive run skipped for drift raises the task's
// effective priority by 1, up to +5, until one of its runs starts. A task whose priority is more than 5
// below that of a task that is always due can therefore still be starved, and so can a backfilling task,
// which is never skipped and so gets no boost. Priority has no effect while slots are free.
func WithPriority(p int) SchedulingOption {
	return func(o *schedulingOptions) error {
		o.Priority = p
		return nil
	}
}

// WithSkipCallback sets a callback called once when a run is skipped because it started more than
// MaxDrift late. The task is not gone: the skipped window is merged into its next run. The callback runs
// asynchronously, never blocks scheduling, and Stop waits for it. It is never called for backfilling
// tasks, which are not skipped.
func WithSkipCallback(f SkipCallback) SchedulingOption {
	return func(o *schedulingOptions) error {
		if f == nil {
			return errors.New("skip callback must not be nil")
		}
		o.OnSkip = f
		return nil
	}
}

// WithRemovedCallback sets a callback called when the task is removed (RemoveTask) or replaced by a new
// registration with the same ID, that is, when it will never run again. It is not called for drift
// skips; see WithSkipCallback.
func WithRemovedCallback(f RemovedCallback) SchedulingOption {
	return func(o *schedulingOptions) error {
		if f == nil {
			return errors.New("removed callback must not be nil")
		}
		o.OnRemoved = f
		return nil
	}
}

// WithCompletedCallback sets a callback called each time the scheduler completes the task because of a run
// limit (WithMaxRuns or WithNotAfter), with a snapshot of the task and the reason. Completion does not
// delete the task's saved state or run log; this callback is where a host that wants them gone calls
// StateStore.Delete. It is not called for a task that is removed or replaced, and the removed callback is
// not called for a completed task. It runs asynchronously, never blocks scheduling, and Stop waits for it.
//
// A completed ID that is registered again, for example after a restart, completes again from its saved
// state, so the callback fires again: it must be idempotent.
func WithCompletedCallback(f CompletedCallback) SchedulingOption {
	return func(o *schedulingOptions) error {
		if f == nil {
			return errors.New("completed callback must not be nil")
		}
		o.OnCompleted = f
		return nil
	}
}

// unitMeta is the main loop's record of a unit's current window and history. Tasks and callbacks see it
// through an Invocation.
type unitMeta struct {
	ExpectedTriggerTime time.Time
	ActualTriggerTime   time.Time

	TriggerWindowStart time.Time
	TriggerWindowEnd   time.Time

	LastSuccess *time.Time
	LastFailure *time.Time
	LastRun     *time.Time

	Count     int
	Succeeded int
	Failed    int

	LastError error
}

// runState is the context created by one Start call and the function that cancels it.
type runState struct {
	ctx    context.Context
	cancel context.CancelFunc
}

// currentCtx returns the scheduler context of the current or last Start, or nil if the scheduler never started.
func (s *Scheduler) currentCtx() context.Context {
	if r := s.run.Load(); r != nil {
		return r.ctx
	}
	return nil
}

// Scheduler runs registered tasks on their schedules, giving each run the trigger window it covers. Create
// one with New; it is safe for concurrent use.
type Scheduler struct {
	wg     *sync.WaitGroup
	logger *slog.Logger

	// run holds the context of the current (or last) Start; it is replaced by Start and read from any goroutine.
	run atomic.Pointer[runState]
	// lifecycleMu serialises Start and Stop so that they never interleave.
	lifecycleMu sync.Mutex

	tasks sync.Map

	newTaskCh chan *schedulingUnit
	// loadRetryCh carries units whose state failed to load back to the main loop once their backoff has elapsed.
	loadRetryCh chan *schedulingUnit
	// controlCh carries RunNow, Pause and Resume requests to the main loop.
	controlCh chan controlRequest
	tasksIn   chan *schedulingUnit
	doneCh    chan runResult

	// closed by mainLoop on exit; Stop waits on it before waiting for running tasks
	loopDone chan struct{}
	// drained is closed once every task of the last run has returned and the scheduler is idle again;
	// guarded by lifecycleMu. A Stop that finds the scheduler stopping waits on it.
	drained chan struct{}

	taskTimeout     time.Duration
	scheduleTimeout time.Duration
	queueSize       int
	stateStore      StateStore
	// maxConcurrentRuns is the slot limit; 0 means unlimited.
	maxConcurrentRuns int
	tracerProvider    trace.TracerProvider
	meterProvider     metric.MeterProvider
	loggerProvider    log.LoggerProvider
	tel               *telemetry
	// maxConsecutiveFailures is the suspension limit; 0 means tasks are never suspended.
	maxConsecutiveFailures int
	onSuspend              SuspendCallback

	// owned, queue, running and seq belong to the main loop. owned holds the units whose timers the loop
	// owns, by task ID; queue holds the runs that are due and wait for a slot; running counts occupied
	// slots; seq orders queue entries.
	owned   map[string]*schedulingUnit
	queue   []*schedulingUnit
	running int
	seq     uint64

	state atomic.Int32

	// storeErrors counts the failed calls of the state store, and lastStoreErr, with the time it happened, is
	// the latest of them. They feed Health.
	storeErrors    atomic.Int64
	storeErrMu     sync.Mutex
	lastStoreErr   error
	lastStoreErrAt time.Time
}

// TaskInfo is a read-only snapshot of a registered task. Zero times mean "never" or "not applicable".
// Snapshots are copies: they never change after being returned and are safe to use from any goroutine.
type TaskInfo struct {
	ID string

	// Status is what the task is doing; see TaskStatus.
	Status TaskStatus
	// Problem is why the task is not being scheduled while its status is StatusStalled: the error of its
	// schedule or of loading its saved state. It is nil for every other status.
	Problem error

	// NextRunTime is when the next run is due to start (the expected trigger time, or now when that has
	// passed). It is zero while the scheduler is not running, while a run executes and when the task's
	// schedule failed.
	NextRunTime time.Time
	// Window is the trigger window of the upcoming run while the task is waiting,
	// and of the executing run while its status is StatusRunning.
	Window Window

	// Stats is the task's run history: counts, last run times and the last error.
	Stats

	// Priority is the task's priority (see WithPriority).
	Priority int
	// Tags are the task's tags (see WithTags). It is a copy: changing it does not affect the scheduler.
	Tags map[string]string
}

// TaskStatus is what a registered task is doing. A task has exactly one status; when more than one could
// apply, the first of running, queued, paused, suspended, stalled, waiting and idle is reported.
type TaskStatus int

const (
	// StatusIdle means the task is registered but is not being scheduled, because the scheduler is not
	// running or the task has not been scheduled yet.
	StatusIdle TaskStatus = iota
	// StatusWaiting means the task's next run is scheduled and its timer is pending. A task whose retry is
	// waiting for its delay is waiting too.
	StatusWaiting
	// StatusQueued means a run is due and waits for a free slot (see WithMaxConcurrentRuns). NextRunTime is
	// then that run's expected trigger time.
	StatusQueued
	// StatusRunning means a run is executing.
	StatusRunning
	// StatusPaused means the task was paused with Pause and is not scheduled until it is resumed. A task that is
	// paused while a run executes reports StatusRunning until the run ends.
	StatusPaused
	// StatusSuspended means the task was suspended after too many consecutive failures and is not scheduled
	// until it is registered again (see WithMaxConsecutiveFailures).
	StatusSuspended
	// StatusStalled means the task is registered but not scheduled, because computing its next run or loading
	// its saved state failed; TaskInfo.Problem holds the error. A failed load is retried (see
	// StateStore), and a failing schedule is asked again when the task is registered again or the
	// scheduler is restarted.
	StatusStalled
)

// String returns "idle", "waiting", "queued", "running", "paused", "suspended" or "stalled".
func (t TaskStatus) String() string {
	switch t {
	case StatusIdle:
		return "idle"
	case StatusWaiting:
		return "waiting"
	case StatusQueued:
		return "queued"
	case StatusRunning:
		return "running"
	case StatusPaused:
		return "paused"
	case StatusSuspended:
		return "suspended"
	case StatusStalled:
		return "stalled"
	}
	return fmt.Sprintf("TaskStatus(%d)", int(t))
}

// status derives the unit's status. The checks are in order of precedence.
func (su *schedulingUnit) status() TaskStatus {
	switch {
	case su.running:
		return StatusRunning
	case su.queued:
		return StatusQueued
	case su.paused:
		return StatusPaused
	case su.suspended:
		return StatusSuspended
	case su.problem != nil:
		return StatusStalled
	case !su.nextRun.IsZero():
		return StatusWaiting
	}
	return StatusIdle
}

// publish builds an immutable snapshot of the unit's state and makes it visible to inspectors.
// It must only be called by the goroutine that currently owns the unit (RegisterTask, then the main loop).
func (su *schedulingUnit) publish() {
	m := su.meta
	info := TaskInfo{
		ID:          su.ID(),
		NextRunTime: su.nextRun,
		Window:      Window{Start: m.TriggerWindowStart, End: m.TriggerWindowEnd},
		Tags:        su.options.Tags,
		Stats: Stats{
			Count:     m.Count,
			Succeeded: m.Succeeded,
			Failed:    m.Failed,
			LastError: m.LastError,
		},
		Status:   su.status(),
		Problem:  su.problem,
		Priority: su.options.Priority,
	}
	if m.LastRun != nil {
		info.LastRun = *m.LastRun
	}
	if m.LastSuccess != nil {
		info.LastSuccess = *m.LastSuccess
	}
	if m.LastFailure != nil {
		info.LastFailure = *m.LastFailure
	}
	su.info.Store(&info)
}

// runResult is sent by a task goroutine to the main loop, the sole owner of
// per-task mutable state, when a run has finished.
type runResult struct {
	unit        *schedulingUnit
	inv         *Invocation
	annotations map[string]string
	start       time.Time
	finished    time.Time
	err         error
	// retry is set when the attempt failed and is retried at retryAt; the invocation is then not finished.
	retry   bool
	retryAt time.Time
}

type schedulingUnit struct {
	task     Task
	schedule Schedule

	// storeMu makes "the task is still registered, so write its result" and "the task was removed, so delete its
	// state" exclusive: otherwise a write that has passed the registration check could land after RemoveTask
	// has deleted the state, and bring it back.
	storeMu sync.Mutex

	// paused is set by Pause and cleared by Resume, by a start of the scheduler and by replacement. A paused unit
	// is not scheduled. manual is set while the current invocation was started by RunNow. Both are owned by the
	// main loop.
	paused bool
	manual bool

	// problem is why the unit is not being scheduled: the error of its schedule or of loading its state. It is
	// nil while the unit is scheduled, and is owned by the main loop.
	problem error

	// loadFailures counts the failed loads of the unit's saved state in a row; it sets the backoff before the
	// next attempt. It is owned by the main loop.
	loadFailures int

	meta    *unitMeta
	options schedulingOptions

	// coveredUntil is the end of the last executed window; every new window starts here.
	// It is zero until the unit is first scheduled while the scheduler runs, which sets the window origin.
	coveredUntil time.Time
	// hasRun reports whether any window has been executed, i.e. whether coveredUntil is a previous window end.
	hasRun bool

	// nextRun is when the armed timer fires; zero when nothing is pending. running is true while a run executes.
	// Both are owned by the main loop and published to inspectors through info.
	nextRun time.Time
	running bool
	// info is the latest published snapshot. Its only writers are RegisterTask (before the unit is stored)
	// and the main loop, so readers can load it at any time.
	info atomic.Pointer[TaskInfo]

	timer *time.Timer

	backfilling bool
	// backfillFrom is where the current backfill started; it is only meaningful while backfilling is set.
	backfillFrom time.Time
	// consecutiveFailures counts failed runs since the last success; suspended is set when it reaches the
	// scheduler's limit. Both are owned by the main loop.
	consecutiveFailures int
	suspended           bool
	// restored is true once the unit's saved state has been loaded (or there was none).
	restored bool
	// retryPending makes the next timer of a backfilling unit fire after backfillRetryDelay.
	retryPending bool

	// invocationID and attempt identify the invocation in progress and its current attempt. retryable and
	// retryDeadline are fixed when the invocation starts: a retry is allowed (the policy exists and the
	// deadline could be computed) and must be due before the deadline unless the unit is backfilling.
	// lastAttemptInv and lastAttemptErr describe the last executed attempt while a retry is pending.
	// All are owned by the main loop.
	invocationID   string
	attempt        int
	retryable      bool
	retryDeadline  time.Time
	lastAttemptInv *Invocation
	lastAttemptErr error

	// queued is true while the unit's due run waits in the ready queue and
	// seq orders it among equals. consecutiveSkips counts runs skipped for drift since a run last started.
	// All are owned by the main loop.
	queued           bool
	seq              uint64
	consecutiveSkips int

	onError     ErrorCallback
	onSuccess   SuccessCallback
	onSkip      SkipCallback
	onRemoved   RemovedCallback
	onCompleted CompletedCallback
}

// New returns an idle scheduler configured by opts. Call Start to begin running registered tasks. A nil
// option is ignored.
//
// Without options the scheduler discards all log output, keeps task progress in memory (see
// NewMemoryStateStore), has a task timeout of 30 days (WithTaskTimeout), a schedule and state store timeout
// of one minute (WithScheduleTimeout), an internal queue size of 100 (WithQueueSize), no limit on concurrent
// runs (WithMaxConcurrentRuns), and suspends a task after 10 consecutive failures
// (WithMaxConsecutiveFailures). Per task, a run may start up to 30 seconds late before it is skipped
// (WithMaxDrift) and has no retries (WithRetry).
func New(opts ...SchedulerOption) *Scheduler {
	scheduler := &Scheduler{
		wg:              &sync.WaitGroup{},
		tasks:           sync.Map{},
		logger:          discardLogger(),
		taskTimeout:     30 * 24 * time.Hour,
		scheduleTimeout: time.Minute,
		queueSize:       100,
		stateStore:      NewMemoryStateStore(),

		maxConsecutiveFailures: 10,
	}
	scheduler.state.Store(stateIdle) // Initialize state

	for _, opt := range opts {
		if opt != nil { // a nil option has nothing to apply, and New has no error to report it with
			opt(scheduler)
		}
	}

	// Channels are created after the options so that their buffer size can be configured.
	scheduler.queueSize = max(scheduler.queueSize, 1)
	scheduler.maxConcurrentRuns = max(scheduler.maxConcurrentRuns, 0)
	scheduler.maxConsecutiveFailures = max(scheduler.maxConsecutiveFailures, 0)
	scheduler.tel = newTelemetry(scheduler.tracerProvider, scheduler.meterProvider, scheduler.loggerProvider)
	scheduler.newTaskCh = make(chan *schedulingUnit, scheduler.queueSize)
	scheduler.loadRetryCh = make(chan *schedulingUnit, scheduler.queueSize)
	scheduler.controlCh = make(chan controlRequest, scheduler.queueSize)
	scheduler.tasksIn = make(chan *schedulingUnit, scheduler.queueSize)
	scheduler.doneCh = make(chan runResult, scheduler.queueSize)

	return scheduler
}

// ID returns the task's ID, fixed at registration.
func (su *schedulingUnit) ID() string {
	return su.options.ID
}

// RegisterTask stores a task under its ID, replacing any task already registered with that ID.
// It returns an error, wrapping ErrInvalidTask, ErrInvalidSchedule and/or ErrInvalidOption, and registers
// nothing (an existing task with the same ID is left untouched) when: the task or schedule is nil, an
// interval is not positive, a one-time schedule has the zero time, a CronSchedule was not built with Cron,
// an option was given an invalid value (a negative MaxDrift, a MaxRuns that is not positive, a nil
// callback, an invalid RetryPolicy), NotAfter is not after NotBefore, backfill is enabled without
// NotBefore, or a retry's InitialDelay is not less than MaxDrift. All problems are reported together.
func (s *Scheduler) RegisterTask(task Task, schedule Schedule, options ...SchedulingOption) error {
	opts := defaultSchedulingOptions()
	var optionErrs []error
	for _, opt := range options {
		if opt == nil {
			optionErrs = append(optionErrs, fmt.Errorf("%w: an option must not be nil", ErrInvalidOption))
			continue
		}
		if err := opt(&opts); err != nil {
			optionErrs = append(optionErrs, fmt.Errorf("%w: %w", ErrInvalidOption, err))
		}
	}

	// The ID is fixed here, once: an empty ID means "generate one".
	if opts.ID == "" {
		opts.ID = "task-" + rand.Text()
	}

	// Validate before anything has side effects, so a rejected registration leaves an existing task untouched.
	if err := errors.Join(append(optionErrs, validateRegistration(task, schedule, opts))...); err != nil {
		return err
	}

	newSchedulingUnit := &schedulingUnit{
		task:     task,
		schedule: schedule,
		options:  opts,
		meta:     &unitMeta{},

		onSuccess:   opts.OnSuccess,
		onError:     opts.OnError,
		onSkip:      opts.OnSkip,
		onRemoved:   opts.OnRemoved,
		onCompleted: opts.OnCompleted,
	}

	newSchedulingUnit.publish()

	// Swap the new unit in atomically; exactly the unit it displaced (if any) is cancelled.
	id := newSchedulingUnit.ID()
	previous, replaced := s.tasks.Swap(id, newSchedulingUnit)
	if replaced {
		s.log(slog.LevelInfo, "Task replaced", slog.String("task", id))
		// The main loop stops the overwritten unit's timer when it sees the new unit;
		// a stale timer that fires first is dropped by the main loop's identity check.
		if existingUnit, ok := previous.(*schedulingUnit); ok && existingUnit.onRemoved != nil {
			callbackCtx := context.Background()
			if c := s.currentCtx(); c != nil {
				callbackCtx = c
			}
			s.trace("Calling removed callback for overwritten task", slog.String("task", id))
			f := existingUnit.onRemoved
			go f(callbackCtx) // Run in a goroutine to avoid blocking registration
		}
	}

	if !replaced {
		s.log(slog.LevelInfo, "Task registered", slog.String("task", id))
	}

	// Send the new unit to the main loop for scheduling its *first* run (or rescheduling if Start was already called).
	// Only send if the scheduler is actually running.
	if s.state.Load() == stateRunning {
		select {
		case <-s.currentCtx().Done():
			s.log(slog.LevelDebug, "Scheduler context done, cannot schedule newly registered task", slog.String("task", id))
		case s.newTaskCh <- newSchedulingUnit:
			s.trace("New/overwritten task sent for scheduling", slog.String("task", id))
		}
	} else {
		s.trace("Scheduler not running, task registered but not scheduled yet", slog.String("task", id))
	}

	return nil
}

func (s *Scheduler) scheduleTask(su *schedulingUnit) {
	s.scheduleWindow(su, nil)
}

// scheduleWindow computes the task's next window and sets its timer. Every window starts at
// coveredUntil. Normally the window ends at the schedule's next point after that start. When
// skippedEnd is set, the previous run was skipped for drift: the new window then also covers
// it and ends at the first point of the schedule after now.
func (s *Scheduler) scheduleWindow(su *schedulingUnit, skippedEnd *time.Time) {
	if s.state.Load() != stateRunning {
		s.trace("Scheduler not running, skipping task scheduling", slog.String("task", su.ID()))
		return
	}

	if su.suspended {
		s.trace("Task is suspended, not scheduling", slog.String("task", su.ID()))
		return
	}

	if su.paused {
		s.trace("Task is paused, not scheduling", slog.String("task", su.ID()))
		return
	}

	s.trace("Scheduling task", slog.String("task", su.ID()))
	// Captured here, on the main loop, so that a timer left over from a previous Start cannot read the context of a later one.
	schedCtx := s.currentCtx()
	ctx, cancel := withOptionalTimeout(schedCtx, s.scheduleTimeout)
	defer cancel()

	if !su.restored && !s.restore(ctx, su) {
		return
	}
	if s.maxRunsReached(su) {
		s.complete(su, CompletedMaxRuns)
		return
	}

	isBackfill := su.options.Backfill && su.options.NotBefore != nil
	now := time.Now()

	if su.coveredUntil.IsZero() {
		// Window origin: NotBefore when backfilling, otherwise the moment the task is first scheduled.
		if isBackfill {
			su.coveredUntil = *su.options.NotBefore
		} else {
			su.coveredUntil = now
		}
	}
	triggerWindowStart := su.coveredUntil

	var triggerWindowEnd time.Time
	var err error
	if skippedEnd == nil {
		var ref *time.Time
		if su.hasRun {
			ref = &triggerWindowStart
		}
		triggerWindowEnd, err = su.schedule.Next(ctx, triggerWindowStart, ref)
	} else {
		triggerWindowEnd = *skippedEnd
		for err == nil && !triggerWindowEnd.After(now) {
			// Catching up steps through every missed point on the main loop, which can take very long after a
			// long outage on a short interval; a stop must not have to wait for it.
			if schedCtx.Err() != nil {
				s.trace("Scheduler stopped while catching up", slog.String("task", su.ID()))
				return
			}
			var next time.Time
			next, err = su.schedule.Next(ctx, triggerWindowStart, &triggerWindowEnd)
			if err == nil && !next.After(triggerWindowEnd) {
				err = fmt.Errorf("schedule did not advance past %s", triggerWindowEnd)
			}
			triggerWindowEnd = next
		}
	}
	if errors.Is(err, ErrNoMoreRuns) {
		s.log(slog.LevelDebug, "Schedule has no more runs", slog.String("task", su.ID()))
		s.complete(su, CompletedScheduleExhausted)
		return
	}
	if err != nil && schedCtx.Err() != nil {
		// The scheduler stopped while the schedule was computing, so the error is the cancellation, not a
		// failure of the schedule. The next Start schedules the task again.
		s.trace("Scheduler stopped while computing the next run", slog.String("task", su.ID()), slog.Any("error", err))
		return
	}
	if err != nil {
		s.log(slog.LevelError, "Failed to get next run time from schedule", slog.Any("error", err), slog.String("task", su.ID()), slog.Time("windowStart", triggerWindowStart))
		s.tel.recordScheduleFailure(schedCtx, su.ID(), err)
		su.nextRun = time.Time{}
		su.problem = err
		su.publish()
		return
	}

	// A schedule that returned a time before the window start (a past one-time schedule) gets an empty window.
	if triggerWindowEnd.Before(triggerWindowStart) {
		triggerWindowStart = triggerWindowEnd
	}

	if su.options.NotAfter != nil && triggerWindowEnd.After(*su.options.NotAfter) {
		s.complete(su, CompletedNotAfter)
		return
	}

	var expectedTriggerTime time.Time
	if isBackfill && !triggerWindowEnd.After(now) {
		expectedTriggerTime = now
		if !su.backfilling {
			su.backfilling = true
			su.backfillFrom = triggerWindowStart
			s.log(slog.LevelInfo, "Task backfilling", slog.String("task", su.ID()), slog.Time("from", triggerWindowStart))
		}
		s.trace("Task is backfilling", slog.String("task", su.ID()), slog.Time("windowStart", triggerWindowStart), slog.Time("windowEnd", triggerWindowEnd))
	} else {
		// Drift is measured from the window end, so a run delayed by its own previous run counts as late.
		expectedTriggerTime = triggerWindowEnd
		if su.backfilling {
			su.backfilling = false
			s.log(slog.LevelInfo, "Task caught up", slog.String("task", su.ID()), slog.Time("from", su.backfillFrom), slog.Time("to", triggerWindowStart))
		}
	}

	su.meta.TriggerWindowStart = triggerWindowStart
	su.meta.TriggerWindowEnd = triggerWindowEnd
	su.meta.ExpectedTriggerTime = expectedTriggerTime
	su.manual = false

	s.startInvocation(ctx, su)

	fireAfter := expectedTriggerTime.Sub(now)

	if su.backfilling && fireAfter < 0 {
		fireAfter = 0
	} else if !su.backfilling && fireAfter < 0 {
		s.log(slog.LevelDebug, "Normal task's expected trigger time is in the past. Firing immediately.", slog.String("task", su.ID()), slog.Time("expectedTriggerTime", expectedTriggerTime), slog.Duration("fireAfter", fireAfter))
		fireAfter = 0
	} else if fireAfter < 0 {
		s.log(slog.LevelError, "Unexpected negative fireAfter duration. Setting to 0.", slog.String("task", su.ID()), slog.Time("expectedTriggerTime", expectedTriggerTime), slog.Duration("fireAfter", fireAfter))
		fireAfter = 0
	}

	if su.retryPending {
		su.retryPending = false
		if su.backfilling {
			fireAfter = backfillRetryDelay
		}
	}

	s.log(slog.LevelDebug, "Scheduling task timer", slog.String("task", su.ID()), slog.String("fireAfter", fireAfter.String()), slog.Time("expectedTriggerTime", expectedTriggerTime), slog.Time("now", now), slog.Bool("backfilling", su.backfilling), slog.Time("windowStart", triggerWindowStart), slog.Time("windowEnd", triggerWindowEnd))

	s.armTimer(su, schedCtx, fireAfter)
	su.nextRun = now.Add(fireAfter)
	su.problem = nil
	su.publish()
}

// adopt makes the loop the owner of a unit, scheduling it for the first time in this run of the scheduler.
func (s *Scheduler) adopt(su *schedulingUnit) {
	if prev := s.owned[su.ID()]; prev != nil && prev != su {
		s.release(prev) // superseded by an overwrite
	}
	s.owned[su.ID()] = su
	su.loadFailures = 0 // a new start of the scheduler begins with the shortest backoff
	su.paused = false   // and ends a pause
	s.scheduleTask(su)  // Calculate next run time and set timer
}

// armTimer replaces the unit's timer with one that queues the unit after fireAfter.
func (s *Scheduler) armTimer(su *schedulingUnit, schedCtx context.Context, fireAfter time.Duration) {
	if su.timer != nil {
		su.timer.Stop()
	}
	expectedTriggerTime := su.meta.ExpectedTriggerTime
	su.timer = time.AfterFunc(fireAfter, func() {
		fireTime := time.Now()
		if s.state.Load() != stateRunning {
			s.trace("Timer fired but scheduler not running.", slog.String("task", su.ID()))
			return
		}
		s.trace("Task timer fired", slog.String("task", su.ID()), slog.Time("fireTime", fireTime), slog.Time("expectedTriggerTime", expectedTriggerTime))

		select {
		case <-schedCtx.Done():
			s.trace("Scheduler context done, not queueing task", slog.String("task", su.ID()))
			return
		case s.tasksIn <- su:
			s.trace("Task queued for execution", slog.String("task", su.ID()))
		}
	})
}

// startInvocation begins a new invocation for the window just computed: a new ID, attempt 1 and, for a
// task with a retry policy, the time its retries must be due before. A schedule error while computing it
// means no retries for this invocation.
func (s *Scheduler) startInvocation(ctx context.Context, su *schedulingUnit) {
	su.invocationID = rand.Text()
	su.attempt = 1
	su.retryable = false
	su.retryDeadline = time.Time{}
	su.lastAttemptInv = nil
	su.lastAttemptErr = nil

	if su.options.Retry == nil {
		return
	}
	if su.backfilling {
		su.retryable = true
		return
	}
	end := su.meta.TriggerWindowEnd
	nextTick, err := su.schedule.Next(ctx, su.meta.TriggerWindowStart, &end)
	if err != nil {
		s.log(slog.LevelError, "Failed to compute the next scheduled time; the invocation is not retried", slog.Any("error", err), slog.String("task", su.ID()))
		return
	}
	su.retryable = true
	su.retryDeadline = end.Add(su.options.MaxDrift)
	if nextTick.Before(su.retryDeadline) {
		su.retryDeadline = nextTick
	}
}

// processTask handles a fired timer: a run that is already too late is skipped, any other run joins the
// ready queue and starts as soon as a slot is free.
func (s *Scheduler) processTask(su *schedulingUnit) {
	s.trace("Processing task", slog.String("task", su.ID()), slog.Time("windowStart", su.meta.TriggerWindowStart), slog.Time("windowEnd", su.meta.TriggerWindowEnd))
	if su.queued || su.paused {
		return
	}
	now := time.Now()
	if s.tooLate(su, now) {
		s.dropLate(su, now)
		return
	}

	s.enqueue(su)
}

// enqueue puts the unit's due run in the ready queue and starts it as soon as a slot is free.
func (s *Scheduler) enqueue(su *schedulingUnit) {
	s.seq++
	su.seq = s.seq
	su.queued = true
	su.nextRun = su.meta.ExpectedTriggerTime
	su.publish()
	s.queue = append(s.queue, su)
	s.dispatch()
}

// tooLate reports whether the unit's due run has drifted beyond its maximum drift. Backfilling runs are
// never too late.
func (s *Scheduler) tooLate(su *schedulingUnit, now time.Time) bool {
	return !su.backfilling && now.Sub(su.meta.ExpectedTriggerTime) > su.options.MaxDrift
}

// dropLate handles a due run that is too late: an invocation's first attempt is skipped, a retry is
// abandoned.
func (s *Scheduler) dropLate(su *schedulingUnit, now time.Time) {
	if su.attempt > 1 {
		s.abandonRetry(su)
		return
	}
	s.skipRun(su, now)
}

// abandonRetry finalises an invocation whose retry waited in the queue too long: it is not executed, the
// failure of its last executed attempt is the invocation's final outcome and its window is merged forward.
// The failed attempt was recorded with the counts from before the invocation, so the final outcome is saved
// now, together with a record of the retry that did not run.
func (s *Scheduler) abandonRetry(su *schedulingUnit) {
	inv, err := su.lastAttemptInv, su.lastAttemptErr
	s.log(slog.LevelWarn, "Retry dropped: it could not start within MaxDrift", slog.Any("error", err), slog.String("task", su.ID()), slog.Int("attempt", su.attempt))

	failedEnd := su.meta.TriggerWindowEnd
	s.applyOutcome(su, inv.StartedAt(), err)
	su.nextRun = time.Time{}
	su.publish()
	s.record(su, InvocationRecord{Outcome: OutcomeAbandoned, Error: err.Error()})

	s.tel.recordAbandoned(s.currentCtx(), inv, err)
	if su.onError != nil {
		f := su.onError
		ctx, cancel := context.WithCancel(s.currentCtx())
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer cancel()
			f(ctx, inv, err)
		}()
	}
	s.advanceAfterFailure(su, inv, err, failedEnd)
}

// skipRun skips the unit's due run for drift: it is not executed, the skip callback is invoked
// asynchronously and the run's window is merged into the next one.
func (s *Scheduler) skipRun(su *schedulingUnit, now time.Time) {
	drift := now.Sub(su.meta.ExpectedTriggerTime)
	// Only the first skip of a streak is a warning; a task that keeps overrunning would otherwise log every period.
	level := slog.LevelDebug
	if su.consecutiveSkips == 0 {
		level = slog.LevelWarn
	}
	s.log(level, "Task run skipped due to excessive drift; its window is merged into the next run", slog.String("task", su.ID()), slog.Time("expectedTriggerTime", su.meta.ExpectedTriggerTime), slog.Time("actualTime", now), slog.Duration("drift", drift), slog.Duration("maxDrift", su.options.MaxDrift), slog.Time("windowStart", su.meta.TriggerWindowStart), slog.Time("windowEnd", su.meta.TriggerWindowEnd))

	su.consecutiveSkips++

	// Describe the skipped run before scheduleWindow overwrites the unit's window with the merged one.
	inv := s.newInvocation(su, now)
	inv.seal()
	s.tel.recordSkip(s.currentCtx(), inv)
	if su.onSkip != nil {
		f := su.onSkip
		ctx, cancel := context.WithCancel(s.currentCtx())
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer cancel()
			f(ctx, inv)
		}()
	}
	s.record(su, InvocationRecord{Outcome: OutcomeSkipped, SkippedAt: now})
	skippedEnd := su.meta.TriggerWindowEnd
	s.scheduleWindow(su, &skippedEnd)
}

// effectivePriority is the unit's priority plus its fairness boost, capped at maxBoost.
func (su *schedulingUnit) effectivePriority() int {
	return su.options.Priority + min(su.consecutiveSkips, maxBoost)
}

// ranksBefore reports whether a's queued run should start before b's.
func ranksBefore(a, b *schedulingUnit) bool {
	if pa, pb := a.effectivePriority(), b.effectivePriority(); pa != pb {
		return pa > pb
	}
	da := a.meta.ExpectedTriggerTime.Add(a.options.MaxDrift)
	db := b.meta.ExpectedTriggerTime.Add(b.options.MaxDrift)
	if !da.Equal(db) {
		return da.Before(db)
	}
	return a.seq < b.seq
}

// dispatch starts queued runs, best ranked first, while slots are free.
func (s *Scheduler) dispatch() {
	for len(s.queue) > 0 && (s.maxConcurrentRuns == 0 || s.running < s.maxConcurrentRuns) {
		now := time.Now()
		best := 0
		for i := 1; i < len(s.queue); i++ {
			if ranksBefore(s.queue[i], s.queue[best]) {
				best = i
			}
		}
		su := s.queue[best]
		s.queue = append(s.queue[:best], s.queue[best+1:]...)
		su.queued = false

		if !s.isRegistered(su) {
			s.trace("Mainloop: Queued run of overwritten or removed task dropped", slog.String("task", su.ID()))
			s.release(su)
			continue
		}
		if s.tooLate(su, now) {
			s.dropLate(su, now)
			continue
		}
		s.startRun(su, now)
	}
}

// release stops the timer of a unit the main loop owns and forgets it.
func (s *Scheduler) release(u *schedulingUnit) {
	if u.timer != nil {
		u.timer.Stop()
	}
	if s.owned[u.ID()] == u {
		delete(s.owned, u.ID())
	}
}

// startRun executes the unit's due run in its own goroutine and occupies a slot until its result is handled.
func (s *Scheduler) startRun(su *schedulingUnit, now time.Time) {
	schedCtx := s.currentCtx()
	ctx, cancel := context.WithCancel(schedCtx)

	if su.consecutiveSkips > 0 {
		s.log(slog.LevelInfo, "Task runs again after skips", slog.String("task", su.ID()), slog.Int("skipped", su.consecutiveSkips))
	}
	su.consecutiveSkips = 0
	s.running++
	inv := s.newInvocation(su, now)
	ctx, span := s.tel.startRun(ctx, inv)
	policy, retryable, backfilling, deadline := su.options.Retry, su.retryable, su.backfilling, su.retryDeadline
	su.running = true
	su.nextRun = time.Time{}
	su.publish()

	s.trace("Task running", slog.String("task", su.ID()))

	s.wg.Add(1)
	go func(taskUnit *schedulingUnit) {
		defer s.wg.Done()
		defer cancel()
		var err error
		func() {
			timeout := s.taskTimeout
			if taskUnit.options.Timeout != nil {
				timeout = *taskUnit.options.Timeout
			}
			taskCtx, taskCancel := withOptionalTimeout(ctx, timeout)
			defer taskCancel()
			// Recover here, not around the whole goroutine, so the result is still
			// recorded and the task rescheduled. runtime.Goexit is not a panic and is not handled.
			defer func() {
				if r := recover(); r != nil {
					err = &PanicError{Value: r, Stack: debug.Stack()}
				}
			}()
			err = taskUnit.task(taskCtx, inv)
		}()
		// From here the invocation is read-only: callbacks cannot annotate it.
		annotations := inv.seal()

		finished := time.Now()
		var retryAt time.Time
		var retry bool
		if retryable && schedCtx.Err() == nil {
			retryAt, retry = policy.retryAfter(inv.Attempt(), err, finished, backfilling, deadline)
		}
		s.tel.endRun(ctx, span, inv, annotations, finished, err, retryAt)

		if retry {
			s.log(slog.LevelDebug, "Task attempt failed; retrying", slog.Any("error", err), slog.String("task", taskUnit.ID()), slog.Int("attempt", inv.Attempt()), slog.Time("retryAt", retryAt))
		} else if err != nil {
			// A panic is a bug in the task, so every one is logged with its stack. Other failures are
			// logged as state changes by applyOutcome.
			var panicErr *PanicError
			if errors.As(err, &panicErr) {
				s.log(slog.LevelError, "Task panicked", slog.Any("error", err), slog.String("task", taskUnit.ID()), slog.String("stack", string(panicErr.Stack)))
			}
			if taskUnit.onError != nil {
				f := taskUnit.onError
				f(ctx, inv, err)
			}
		} else {
			s.log(slog.LevelDebug, "Task finished successfully", slog.String("task", taskUnit.ID()), slog.String("finished_time", finished.Format(time.RFC3339)), slog.String("start_time", now.Format(time.RFC3339)), slog.String("duration", finished.Sub(now).String()))
			if taskUnit.onSuccess != nil {
				f := taskUnit.onSuccess
				f(ctx, inv)
			}
		}

		select {
		case <-schedCtx.Done():
			s.trace("Scheduler context done, not reporting run result.", slog.String("task", taskUnit.ID()))
		case s.doneCh <- runResult{unit: taskUnit, inv: inv, annotations: annotations, start: now, finished: finished, err: err, retry: retry, retryAt: retryAt}:
			s.trace("Run result sent to main loop.", slog.String("task", taskUnit.ID()))
		}
	}(su)
}

// maxRunsReached reports whether the unit's run count has reached its maximum number of runs.
func (s *Scheduler) maxRunsReached(su *schedulingUnit) bool {
	return su.options.MaxRuns != nil && su.meta.Count >= *su.options.MaxRuns
}

// complete ends a unit that reached a run limit: it stops its timer, drops it from the registered tasks and
// calls the completed callback. It never touches the state store, so saved state and the run log stay. The
// unit is only dropped, and the callback only called, if it is still the registered one: a task that was
// replaced or removed in the meantime is left alone. It must be called on the main loop.
func (s *Scheduler) complete(su *schedulingUnit, reason CompletionReason) {
	su.nextRun = time.Time{}
	su.publish()
	s.release(su)
	if !s.tasks.CompareAndDelete(su.ID(), su) {
		s.trace("Completed task was already removed or replaced", slog.String("task", su.ID()))
		return
	}
	s.log(slog.LevelInfo, "Task completed; its saved state is kept", slog.String("task", su.ID()), slog.String("reason", reason.String()), slog.Int("runs", su.meta.Count))

	if su.onCompleted == nil {
		return
	}
	f := su.onCompleted
	info := snapshot(su)
	ctx, cancel := context.WithCancel(s.currentCtx())
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		f(ctx, info, reason)
	}()
}

// suspend stops scheduling a unit that failed too often and reports it to the suspend callback.
func (s *Scheduler) suspend(su *schedulingUnit, inv *Invocation, err error) {
	s.log(slog.LevelError, "Task suspended after too many consecutive failures; register it again to resume", slog.Any("error", err), slog.String("task", su.ID()), slog.Int("failures", su.consecutiveFailures))
	su.suspended = true
	su.nextRun = time.Time{}
	su.publish()
	s.tel.recordSuspension(s.currentCtx(), inv, su.consecutiveFailures, err)

	if s.onSuspend == nil {
		return
	}
	f := s.onSuspend
	ctx, cancel := context.WithCancel(s.currentCtx())
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		f(ctx, inv, err)
	}()
}

// restore loads the unit's saved state the first time it is scheduled. It reports false when the load
// failed: the unit is then left unscheduled, like after a schedule error, and loads again at the next Start.
// Backoff between attempts to load a task's saved state: one second, doubling up to one minute.
const (
	loadRetryMinDelay = time.Second
	loadRetryMaxDelay = time.Minute
)

// loadRetryDelay returns the wait after the n-th failed load in a row (n starts at 1).
func loadRetryDelay(n int) time.Duration {
	if n > 7 {
		return loadRetryMaxDelay
	}
	return min(loadRetryMinDelay<<(n-1), loadRetryMaxDelay)
}

// loadFailed handles a failed load of a task's saved state. The task is not scheduled and never falls back
// to fresh state; the load is tried again after a backoff for as long as the scheduler runs and the task stays
// registered. The first failure of a series is logged as an error and the repeats at debug level.
func (s *Scheduler) loadFailed(su *schedulingUnit, err error) {
	su.loadFailures++
	delay := loadRetryDelay(su.loadFailures)
	if su.loadFailures == 1 {
		s.log(slog.LevelError, "Failed to load task state; the task is not scheduled and the load is retried", slog.Any("error", err), slog.String("task", su.ID()), slog.Duration("retryIn", delay))
	} else {
		s.log(slog.LevelDebug, "Failed to load task state again", slog.Any("error", err), slog.String("task", su.ID()), slog.Int("failures", su.loadFailures), slog.Duration("retryIn", delay))
	}
	su.nextRun = time.Time{}
	su.problem = err
	su.publish()

	// The unit has no run timer while it is not restored, so its timer field holds the retry. release and the
	// main loop's exit stop it, which cancels the retry on stop, removal and replacement.
	schedCtx := s.currentCtx()
	if su.timer != nil {
		su.timer.Stop()
	}
	su.timer = time.AfterFunc(delay, func() {
		select {
		case s.loadRetryCh <- su:
		case <-schedCtx.Done():
		}
	})
}

func (s *Scheduler) restore(ctx context.Context, su *schedulingUnit) bool {
	state, found, err := s.stateStore.Load(ctx, su.ID())
	if err != nil {
		s.storeFailed(ctx, "load", err)
		s.loadFailed(su, err)
		return false
	}
	if su.loadFailures > 0 {
		s.log(slog.LevelInfo, "Task state loaded after failed attempts", slog.String("task", su.ID()), slog.Int("failures", su.loadFailures))
		su.loadFailures = 0
	}
	su.restored = true
	if !found {
		return true
	}

	su.coveredUntil = state.CoveredUntil
	su.hasRun = true
	m := su.meta
	m.Count = state.Count
	m.Succeeded = state.Succeeded
	m.Failed = state.Failed
	m.LastRun = optionalTime(state.LastRun)
	m.LastSuccess = optionalTime(state.LastSuccess)
	m.LastFailure = optionalTime(state.LastFailure)
	if state.LastError != "" {
		m.LastError = errors.New(state.LastError)
	}
	su.publish()
	return true
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func timeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// record passes the unit's state and the record of a run or skip to the store. A failure is logged and
// the unit carries on from memory.
func (s *Scheduler) record(su *schedulingUnit, run InvocationRecord) {
	su.storeMu.Lock()
	defer su.storeMu.Unlock()
	if !s.isRegistered(su) {
		s.trace("Result of a removed or replaced task is not saved", slog.String("task", su.ID()))
		return
	}

	m := su.meta
	state := TaskState{
		TaskID:       su.ID(),
		Tags:         maps.Clone(su.options.Tags),
		CoveredUntil: su.coveredUntil,
		Count:        m.Count,
		Succeeded:    m.Succeeded,
		Failed:       m.Failed,
		LastRun:      timeOrZero(m.LastRun),
		LastSuccess:  timeOrZero(m.LastSuccess),
		LastFailure:  timeOrZero(m.LastFailure),
	}
	if m.LastError != nil {
		state.LastError = m.LastError.Error()
	}
	run.TaskID = su.ID()
	run.ID = su.invocationID
	run.Attempt = su.attempt
	run.Tags = maps.Clone(su.options.Tags)
	run.Manual = su.manual
	run.Window = Window{Start: m.TriggerWindowStart, End: m.TriggerWindowEnd}
	run.ExpectedAt = m.ExpectedTriggerTime

	ctx, cancel := withOptionalTimeout(s.currentCtx(), s.scheduleTimeout)
	defer cancel()
	if err := s.stateStore.Record(ctx, state, run); err != nil {
		s.storeFailed(ctx, "record", err)
		s.log(slog.LevelError, "Failed to save task state", slog.Any("error", err), slog.String("task", su.ID()))
	}
}

// handleRunResult records a finished run on the main loop and reschedules the task if it is still registered.
func (s *Scheduler) handleRunResult(r runResult) {
	su := r.unit

	if r.retry {
		s.handleRetry(r)
		return
	}

	failedEnd := su.meta.TriggerWindowEnd
	s.applyOutcome(su, r.start, r.err)
	su.running = false
	su.nextRun = time.Time{}
	su.publish()

	if !s.isRegistered(su) {
		s.trace("Mainloop: Run result for overwritten or removed task, not rescheduling", slog.String("task", su.ID()))
		return
	}
	run := InvocationRecord{Outcome: OutcomeSucceeded, Annotations: r.annotations, StartedAt: r.start, FinishedAt: r.finished}
	if r.err != nil {
		run.Outcome = OutcomeFailed
		run.Error = r.err.Error()
	}
	s.record(su, run)
	if s.maxRunsReached(su) {
		s.complete(su, CompletedMaxRuns)
		return
	}
	if r.err == nil {
		s.scheduleTask(su)
		return
	}
	s.advanceAfterFailure(su, r.inv, r.err, failedEnd)
}

// handleRetry records a failed attempt that is retried, without touching the task's state, and arms the
// timer of the retry for the same window.
func (s *Scheduler) handleRetry(r runResult) {
	su := r.unit
	su.running = false
	su.nextRun = time.Time{}
	su.publish()

	schedCtx := s.currentCtx()
	if !s.isRegistered(su) || schedCtx.Err() != nil {
		s.trace("Mainloop: Retry for overwritten or removed task, not scheduling", slog.String("task", su.ID()))
		return
	}
	s.record(su, InvocationRecord{Outcome: OutcomeFailed, Error: r.err.Error(), Annotations: r.annotations, StartedAt: r.start, FinishedAt: r.finished})
	if su.paused && !su.manual {
		s.trace("Task paused, its retry is not scheduled", slog.String("task", su.ID()))
		return
	}

	su.lastAttemptInv = r.inv
	su.lastAttemptErr = r.err
	su.attempt++
	s.armTimer(su, schedCtx, max(time.Until(r.retryAt), 0))
	su.nextRun = r.retryAt
	su.publish()
}

// applyOutcome updates the unit's counts and history with the final outcome of an invocation.
func (s *Scheduler) applyOutcome(su *schedulingUnit, start time.Time, err error) {
	now := start
	su.meta.LastRun = &now
	su.meta.Count++
	if err != nil {
		su.consecutiveFailures++
		su.meta.LastFailure = &now
		su.meta.Failed++
		su.meta.LastError = err
		s.logFailure(su, err)
		return
	}
	if su.consecutiveFailures > 0 {
		s.log(slog.LevelInfo, "Task recovered", slog.String("task", su.ID()), slog.Int("failures", su.consecutiveFailures))
	}
	su.consecutiveFailures = 0
	// Only a successful run covers its window.
	su.coveredUntil = su.meta.TriggerWindowEnd
	su.hasRun = true
	su.meta.LastSuccess = &now
	su.meta.Succeeded++
	su.meta.LastError = nil
}

// logFailure logs a failed invocation as a state change: a warning when the task starts failing, debug while
// it keeps failing. A panic was already logged as an error where it was recovered.
func (s *Scheduler) logFailure(su *schedulingUnit, err error) {
	var panicErr *PanicError
	if errors.As(err, &panicErr) {
		return
	}
	if su.consecutiveFailures == 1 {
		s.log(slog.LevelWarn, "Task started failing", slog.Any("error", err), slog.String("task", su.ID()))
		return
	}
	s.log(slog.LevelDebug, "Task failed", slog.Any("error", err), slog.String("task", su.ID()), slog.Int("failures", su.consecutiveFailures))
}

// advanceAfterFailure suspends the unit, re-runs its backfill window or merges the failed window forward.
func (s *Scheduler) advanceAfterFailure(su *schedulingUnit, inv *Invocation, err error, failedEnd time.Time) {
	if s.maxConsecutiveFailures > 0 && su.consecutiveFailures >= s.maxConsecutiveFailures {
		s.suspend(su, inv, err)
		return
	}
	if su.backfilling {
		// The same window is computed again; only the retry is delayed.
		su.retryPending = true
		s.scheduleTask(su)
		return
	}
	// A caught-up task merges the failed window into its next one, like a drift skip without the callback.
	s.scheduleWindow(su, &failedEnd)
}

func (s *Scheduler) isRegistered(su *schedulingUnit) bool {
	currentVal, ok := s.tasks.Load(su.ID())
	if !ok {
		return false
	}
	currentUnit, isUnit := currentVal.(*schedulingUnit)
	return isUnit && currentUnit == su
}

func (s *Scheduler) mainLoop() {
	s.trace("Scheduler main loop started")
	defer s.trace("Scheduler main loop stopped") // Log when loop exits

	loopCtx := s.currentCtx()

	// Units whose timers this loop owns, by task ID. Only the main loop touches
	// unit timers; on exit it stops every one of them.
	// Results and timer firings left in the channels by a previous Start belong to runs that were cut off
	// or to timers that were stopped; their windows stay open and are scheduled again by this Start.
	for drained := false; !drained; {
		select {
		case <-s.doneCh:
		case <-s.tasksIn:
		case <-s.loadRetryCh:
		default:
			drained = true
		}
	}

	s.owned = make(map[string]*schedulingUnit)
	s.queue = nil
	s.running = 0
	s.seq = 0
	owned := s.owned
	defer func() {
		for _, u := range owned {
			if u.timer != nil {
				u.timer.Stop()
			}
			// Timers are stopped and results of runs still in flight are no longer processed.
			// Queued runs are dropped: they are neither executed nor reported.
			u.nextRun = time.Time{}
			u.running = false
			u.queued = false
			u.problem = nil // a stopped scheduler schedules nothing, so no task is stalled; the next start tries again
			u.publish()
		}
		s.queue = nil
		close(s.loopDone)
	}()
	release := s.release

	for {
		select {
		// Case 1: Context canceled (Stop() was called)
		case <-loopCtx.Done():
			s.trace("Mainloop: Context canceled, shutting down")
			return // Exit loop

		// Case 2: first scheduling of a task, requested by RegisterTask and by Start
		case receivedUnit := <-s.newTaskCh:
			// Check if the received unit is still the one registered for its ID.
			if currentVal, ok := s.tasks.Load(receivedUnit.ID()); ok {
				if currentUnit, isUnit := currentVal.(*schedulingUnit); isUnit && currentUnit == receivedUnit {
					// Only schedule if the received unit is the currently registered one.
					s.trace("Mainloop: Received schedule/reschedule request", slog.String("task", receivedUnit.ID()))
					prev := owned[receivedUnit.ID()]
					if prev == receivedUnit {
						// Start and RegisterTask can both ask for the first scheduling of a task. Scheduling it twice
						// would arm a second timer and run a window twice.
						s.trace("Mainloop: Duplicate schedule request, task is already scheduled", slog.String("task", receivedUnit.ID()))
						continue
					}
					s.adopt(receivedUnit)
				} else {
					// Task was overwritten before this schedule request was processed.
					s.trace("Mainloop: Received schedule request for overwritten task, ignoring", slog.String("task", receivedUnit.ID()))
				}
			} else {
				// Task was removed before this schedule request was processed.
				s.trace("Mainloop: Received schedule request for removed task, ignoring", slog.String("task", receivedUnit.ID()))
			}

		// Case 2a: RunNow, Pause and Resume
		case req := <-s.controlCh:
			req.reply <- s.handleControl(req)

		// Case 2b: the backoff after a failed load of a task's saved state has elapsed
		case retryUnit := <-s.loadRetryCh:
			if s.isRegistered(retryUnit) && owned[retryUnit.ID()] == retryUnit && !retryUnit.restored {
				s.trace("Mainloop: Retrying the load of a task's saved state", slog.String("task", retryUnit.ID()))
				s.scheduleTask(retryUnit)
			} else {
				s.trace("Mainloop: Load retry for a removed or replaced task, ignoring", slog.String("task", retryUnit.ID()))
			}

		// Case 3: A task run finished
		case r := <-s.doneCh:
			if s.running > 0 {
				s.running--
			}
			s.handleRunResult(r)
			if !s.isRegistered(r.unit) {
				release(r.unit)
			}
			s.dispatch()

		// Case 4: Task timer fired, ready for processing
		case su := <-s.tasksIn:
			// Check if the received unit 'su' is still the one registered for its ID.
			if currentVal, ok := s.tasks.Load(su.ID()); ok {
				if currentUnit, isUnit := currentVal.(*schedulingUnit); isUnit && currentUnit == su {
					// Only process if the received unit is the currently registered one.
					s.trace("Mainloop: Received ready task", slog.String("task", su.ID()))
					s.processTask(su) // Process the task (check drift, run in goroutine)
				} else {
					// The task was overwritten between timer firing and processing. Ignore.
					s.trace("Mainloop: Received ready task for overwritten task, ignoring", slog.String("task", su.ID()))
					release(su)
				}
			} else {
				// The task was removed between timer firing and processing. Ignore.
				s.trace("Mainloop: Received ready task for removed task, ignoring", slog.String("task", su.ID()))
				release(su)
			}
		}
	}
}

// Start schedules every registered task and runs them until ctx is done or Stop is called. It returns an
// error unless the scheduler is idle: when it is already running, or still stopping after a Stop whose
// tasks have not returned yet.
func (s *Scheduler) Start(ctx context.Context) error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	if currentState := s.state.Load(); currentState != stateIdle {
		if currentState == stateRunning {
			s.trace("Scheduler already running")
			return fmt.Errorf("scheduler already running")
		}
		s.log(slog.LevelDebug, "Scheduler cannot start from current state", slog.Int("state", int(currentState)))
		return fmt.Errorf("scheduler cannot start from state %d", currentState)
	}

	s.trace("Starting scheduler")

	runCtx, cancel := context.WithCancel(ctx)
	s.run.Store(&runState{ctx: runCtx, cancel: cancel})
	s.loopDone = make(chan struct{})
	// Published last: anyone who sees the running state also sees the context.
	s.state.Store(stateRunning)

	s.tel.observe(s)

	//nolint:contextcheck
	go s.mainLoop()

	registered := 0
	s.tasks.Range(func(key, value interface{}) bool {
		registered++
		schedulingUnit := value.(*schedulingUnit)
		select {
		case <-runCtx.Done():
			s.trace("Scheduler context done during initial task registration")
			return false
		case s.newTaskCh <- schedulingUnit:
			s.trace("Existing task queued for scheduling on start", slog.String("task", schedulingUnit.ID()))
		}
		return true
	})
	s.log(slog.LevelInfo, "Scheduler started", slog.Int("tasks", registered))

	return nil
}

// Stop cancels the scheduler and waits for its main loop and for running tasks until they return or ctx is
// done. When ctx ends first, Stop returns an error wrapping ctx.Err(); the work that is still running is
// abandoned: nothing new starts, and the scheduler stays in the stopping state, in which Start returns an
// error, until that work has returned and the scheduler becomes idle and startable again. Another call of
// Stop in the meantime waits for the same shutdown. Pass context.Background() to wait without a bound.
func (s *Scheduler) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	drained, err := s.beginStop()
	if err != nil || drained == nil {
		return err
	}

	// The wait happens outside lifecycleMu so that Start and further Stop calls can observe the
	// stopping state instead of blocking on a slow shutdown.
	select {
	case <-drained:
		return nil
	case <-ctx.Done():
		s.log(slog.LevelWarn, "Stop gave up waiting for running tasks")
		return fmt.Errorf("crunner: stop: %w", ctx.Err())
	}
}

// beginStop moves a running scheduler to stopping and starts draining it. It returns the channel that
// closes once the scheduler is idle, or nil when there is nothing to wait for.
func (s *Scheduler) beginStop() (<-chan struct{}, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	if !s.state.CompareAndSwap(stateRunning, stateStopping) {
		switch currentState := s.state.Load(); currentState {
		case stateIdle:
			s.trace("Scheduler already stopped")
			return nil, nil
		case stateStopping:
			s.trace("Scheduler already stopping, waiting for it to drain")
			return s.drained, nil
		default:
			s.log(slog.LevelDebug, "Scheduler cannot stop from current state", slog.Int("state", int(currentState)))
			return nil, fmt.Errorf("scheduler cannot stop from state %d", currentState)
		}
	}

	s.trace("Stopping scheduler")

	if r := s.run.Load(); r != nil {
		r.cancel()
	}
	s.tel.stopObserving()

	drained := make(chan struct{})
	s.drained = drained
	loopDone := s.loopDone
	go func() {
		// The wait for the loop is here, not under lifecycleMu, so that it is bounded by the callers' contexts
		// like the wait for the tasks: the loop can be stuck in user code, for example a Schedule.Next that
		// ignores its context. mainLoop stops all timers on exit; once it is done nothing adds to wg any more.
		<-loopDone
		s.wg.Wait()
		// Idle is published before drained closes so a caller released by drained can Start at once.
		s.state.Store(stateIdle)
		s.log(slog.LevelInfo, "Scheduler stopped")
		close(drained)
	}()

	return drained, nil
}

// snapshot returns the unit's latest published info with its own copy of the tags.
func snapshot(su *schedulingUnit) TaskInfo {
	info := *su.info.Load()
	info.Tags = maps.Clone(info.Tags)
	return info
}

// Health is a snapshot of the scheduler's condition, for a readiness probe or an alert. See Scheduler.Health.
type Health struct {
	// Running reports whether the scheduler has been started and is not stopping.
	Running bool
	// Registered is the number of registered tasks.
	Registered int
	// Statuses is the number of registered tasks in each status. A status without tasks is absent.
	Statuses map[TaskStatus]int
	// StoreErrors is the number of state store calls (load, record and delete) that failed since the
	// scheduler was created.
	StoreErrors int64
	// LastStoreError is the error of the latest failed state store call, and LastStoreErrorAt when it
	// happened; they are nil and zero until a call fails.
	LastStoreError   error
	LastStoreErrorAt time.Time
}

// Ready reports whether the scheduler is running and no task is stalled. Suspended and paused tasks do not
// make it unready: they are outcomes the host asked for, not failures of the scheduler.
func (h Health) Ready() bool {
	return h.Running && h.Statuses[StatusStalled] == 0
}

// Health returns a snapshot of the scheduler's condition. It is safe to call from any goroutine and does not
// wait for the scheduler's main loop.
func (s *Scheduler) Health() Health {
	h := Health{
		Running:     s.state.Load() == stateRunning,
		Statuses:    map[TaskStatus]int{},
		StoreErrors: s.storeErrors.Load(),
	}
	s.tasks.Range(func(key, value interface{}) bool {
		h.Registered++
		h.Statuses[snapshot(value.(*schedulingUnit)).Status]++
		return true
	})
	s.storeErrMu.Lock()
	h.LastStoreError, h.LastStoreErrorAt = s.lastStoreErr, s.lastStoreErrAt
	s.storeErrMu.Unlock()
	return h
}

// storeFailed counts a failed state store call and remembers its error for Health.
func (s *Scheduler) storeFailed(ctx context.Context, operation string, err error) {
	s.storeErrors.Add(1)
	s.storeErrMu.Lock()
	s.lastStoreErr, s.lastStoreErrAt = err, time.Now()
	s.storeErrMu.Unlock()
	s.tel.recordStoreError(ctx, operation)
}

// ScheduledTasks returns a snapshot of every registered task, ordered by ID.
func (s *Scheduler) ScheduledTasks() []TaskInfo {
	infos := make([]TaskInfo, 0)
	s.tasks.Range(func(key, value interface{}) bool {
		infos = append(infos, snapshot(value.(*schedulingUnit)))
		return true
	})
	sort.Slice(infos, func(i, j int) bool { return infos[i].ID < infos[j].ID })
	return infos
}

// Task returns a snapshot of the task with the given ID, and false when it is not registered.
func (s *Scheduler) Task(id string) (TaskInfo, bool) {
	value, ok := s.tasks.Load(id)
	if !ok {
		return TaskInfo{}, false
	}
	return snapshot(value.(*schedulingUnit)), true
}

// RemoveTask unregisters a task, calls its removed callback and deletes its saved state from the state
// store, using ctx for the deletion. An unknown ID returns an error wrapping ErrTaskNotFound. When the
// deletion fails, the task is still removed and the returned error wraps the store's error.
//
// Removing a task discards its progress: to stop a process and resume later, call Stop instead. Once
// the task is unregistered nothing of it is written to the store any more: a run that is executing when the
// task is removed still finishes and calls its callbacks, but its result is not saved, and a write that is
// already in progress completes before the state is deleted.
func (s *Scheduler) RemoveTask(ctx context.Context, id string) error {
	taskValue, loaded := s.tasks.LoadAndDelete(id)
	if !loaded {
		return fmt.Errorf("task with id %s: %w", id, ErrTaskNotFound)
	}
	su := taskValue.(*schedulingUnit)

	s.log(slog.LevelInfo, "Task removed", slog.String("task", id))

	// The unit's timer, if still pending, fires once and is dropped by the main loop.

	callbackCtx := context.Background()
	if c := s.currentCtx(); c != nil {
		callbackCtx = c
	}
	if su.onRemoved != nil {
		s.trace("Calling removed callback for removed task", slog.String("task", id))
		f := su.onRemoved
		go f(callbackCtx)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	// Holding the unit's store lock, a result that is being written finishes before the state is deleted, and
	// one that has not started finds the task unregistered and is not written at all.
	su.storeMu.Lock()
	err := s.stateStore.Delete(ctx, id)
	su.storeMu.Unlock()
	if err != nil {
		s.storeFailed(ctx, "delete", err)
		s.log(slog.LevelError, "Failed to delete task state", slog.Any("error", err), slog.String("task", id))
		return fmt.Errorf("crunner: delete state of task %s: %w", id, err)
	}

	return nil
}

// withOptionalTimeout derives a context with the given timeout, or without one when timeout <= 0.
func withOptionalTimeout(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeout)
}
