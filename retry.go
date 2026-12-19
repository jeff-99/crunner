package crunner

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// RetryPolicy describes how a task retries a failed attempt within one invocation; see WithRetry.
type RetryPolicy struct {
	// MaxRetries is the number of retries after the first attempt; it must be at least 1.
	MaxRetries int
	// InitialDelay is the delay before the first retry; it must be positive and less than the task's MaxDrift.
	InitialDelay time.Duration
	// Multiplier scales the delay of every further retry. Zero means 2 and 1 gives a constant delay;
	// other values must be at least 1.
	Multiplier float64
	// MaxDelay caps the delay of a retry. Zero means no cap.
	MaxDelay time.Duration
}

// delay returns the wait before retry n (n starts at 1): InitialDelay * Multiplier^(n-1), limited to MaxDelay.
func (p RetryPolicy) delay(n int) time.Duration {
	m := p.Multiplier
	if m == 0 {
		m = 2
	}
	d := float64(p.InitialDelay) * math.Pow(m, float64(max(n-1, 0)))
	if p.MaxDelay > 0 && d > float64(p.MaxDelay) {
		return p.MaxDelay
	}
	if d >= float64(math.MaxInt64) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(d)
}

// WithRetry makes a failed attempt of the task retry the same window after an exponential backoff, without
// jitter, instead of waiting for the next tick. An invocation (the work for one window) then consists of one
// or more attempts. Errors, panics and task timeouts are retried; an error wrapped with Permanent and a
// cancellation by Stop are not.
//
// A retry is only scheduled when it is due before both the window end plus the task's MaxDrift and the task's
// next scheduled time, so MaxDrift is the retry budget: raise it for tasks that retry. This also makes a task
// that overruns its interval run late instead of being skipped. A retry that waits for a free slot beyond
// that budget is dropped. While a task backfills, retries are bounded only by the attempt count. When no
// retry is left or fits, the invocation fails as it would without a policy: its window is merged into the
// next one. Success and error callbacks, counts and suspension see only the invocation's final outcome.
// A policy that is invalid, or whose InitialDelay is not less than MaxDrift, is rejected at registration.
func WithRetry(p RetryPolicy) SchedulingOption {
	return func(o *schedulingOptions) error {
		if err := p.validate(); err != nil {
			return err
		}
		o.Retry = &p
		return nil
	}
}

// validate checks the policy's own fields; the check against MaxDrift is made at registration.
func (p RetryPolicy) validate() error {
	var errs []error
	if p.MaxRetries < 1 {
		errs = append(errs, fmt.Errorf("retry maxRetries must be >= 1, got %d", p.MaxRetries))
	}
	if p.InitialDelay <= 0 {
		errs = append(errs, fmt.Errorf("retry initialDelay must be > 0, got %s", p.InitialDelay))
	}
	if p.Multiplier < 0 || (p.Multiplier > 0 && p.Multiplier < 1) {
		errs = append(errs, fmt.Errorf("retry multiplier must be 0 or >= 1, got %v", p.Multiplier))
	}
	if p.MaxDelay < 0 {
		errs = append(errs, fmt.Errorf("retry maxDelay must be >= 0, got %s", p.MaxDelay))
	}
	return errors.Join(errs...)
}

type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// Permanent marks err as not worth retrying: an attempt that returns it (possibly wrapped) is the
// invocation's final failure, whatever the task's retry policy. The error still unwraps to err and reaches
// callbacks, the state store and telemetry unchanged. Permanent(nil) is nil.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

func isPermanent(err error) bool {
	var p *permanentError
	return errors.As(err, &p)
}

// retryAfter decides whether the failed attempt (1-based) is retried and when the retry is due. deadline is
// the time a retry must be due before; it is ignored while backfilling.
func (p *RetryPolicy) retryAfter(attempt int, err error, finished time.Time, backfilling bool, deadline time.Time) (time.Time, bool) {
	if p == nil || err == nil || attempt > p.MaxRetries || isPermanent(err) {
		return time.Time{}, false
	}
	at := finished.Add(p.delay(attempt))
	if !backfilling && !at.Before(deadline) {
		return time.Time{}, false
	}
	return at, true
}
