package crunner

import (
	"errors"
	"fmt"
	"reflect"
)

var (
	// ErrInvalidTask is returned (wrapped) by RegisterTask when the task function is invalid.
	ErrInvalidTask = errors.New("invalid task")
	// ErrInvalidSchedule is returned (wrapped) by RegisterTask when the schedule is invalid.
	ErrInvalidSchedule = errors.New("invalid schedule")
	// ErrInvalidOption is returned (wrapped) by RegisterTask when a scheduling option is invalid.
	ErrInvalidOption = errors.New("invalid option")
)

// validatable is implemented by schedules that can check their own configuration.
type validatable interface {
	validate() error
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// validateRegistration reports every problem with the registration arguments, joined together.
func validateRegistration(task Task, schedule Schedule, opts SchedulingOptions) error {
	var errs []error

	if task == nil {
		errs = append(errs, fmt.Errorf("%w: task must not be nil", ErrInvalidTask))
	}

	if isNil(schedule) {
		errs = append(errs, fmt.Errorf("%w: schedule must not be nil", ErrInvalidSchedule))
	} else if v, ok := schedule.(validatable); ok {
		if err := v.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%w: %w", ErrInvalidSchedule, err))
		}
	}

	if opts.MaxDrift < 0 {
		errs = append(errs, fmt.Errorf("%w: maxDrift must be >= 0, got %s", ErrInvalidOption, opts.MaxDrift))
	}
	if opts.NotBefore != nil && opts.NotAfter != nil && !opts.NotAfter.After(*opts.NotBefore) {
		errs = append(errs, fmt.Errorf("%w: notAfter (%s) must be after notBefore (%s)", ErrInvalidOption, opts.NotAfter, opts.NotBefore))
	}
	if opts.Backfill && opts.NotBefore == nil {
		errs = append(errs, fmt.Errorf("%w: backfill requires notBefore", ErrInvalidOption))
	}
	if opts.MaxRuns != nil && *opts.MaxRuns <= 0 {
		errs = append(errs, fmt.Errorf("%w: maxRuns must be > 0, got %d", ErrInvalidOption, *opts.MaxRuns))
	}
	if opts.OnSuccess != nil && *opts.OnSuccess == nil {
		errs = append(errs, fmt.Errorf("%w: success callback must not be nil", ErrInvalidOption))
	}
	if opts.OnError != nil && *opts.OnError == nil {
		errs = append(errs, fmt.Errorf("%w: error callback must not be nil", ErrInvalidOption))
	}
	if opts.OnSkip != nil && *opts.OnSkip == nil {
		errs = append(errs, fmt.Errorf("%w: skip callback must not be nil", ErrInvalidOption))
	}
	if opts.OnRemoved != nil && *opts.OnRemoved == nil {
		errs = append(errs, fmt.Errorf("%w: removed callback must not be nil", ErrInvalidOption))
	}
	if opts.OnCompleted != nil && *opts.OnCompleted == nil {
		errs = append(errs, fmt.Errorf("%w: completed callback must not be nil", ErrInvalidOption))
	}

	if p := opts.Retry; p != nil {
		if p.MaxRetries < 1 {
			errs = append(errs, fmt.Errorf("%w: retry maxRetries must be >= 1, got %d", ErrInvalidOption, p.MaxRetries))
		}
		if p.InitialDelay <= 0 {
			errs = append(errs, fmt.Errorf("%w: retry initialDelay must be > 0, got %s", ErrInvalidOption, p.InitialDelay))
		}
		if p.Multiplier < 0 || (p.Multiplier > 0 && p.Multiplier < 1) {
			errs = append(errs, fmt.Errorf("%w: retry multiplier must be 0 or >= 1, got %v", ErrInvalidOption, p.Multiplier))
		}
		if p.MaxDelay < 0 {
			errs = append(errs, fmt.Errorf("%w: retry maxDelay must be >= 0, got %s", ErrInvalidOption, p.MaxDelay))
		}
		if p.InitialDelay >= opts.MaxDrift {
			errs = append(errs, fmt.Errorf("%w: retry initialDelay (%s) must be less than maxDrift (%s)", ErrInvalidOption, p.InitialDelay, opts.MaxDrift))
		}
	}

	return errors.Join(errs...)
}
