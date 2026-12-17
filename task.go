package crunner

import (
	"context"
	"fmt"
)

// Task is the function a scheduler runs. It receives the invocation it is executing: its trigger window,
// the task's tags and history, and Annotate to record what the invocation did.
type Task func(ctx context.Context, inv *Invocation) error

// SimpleTask adapts a function that does not need its invocation into a Task.
func SimpleTask(f func(ctx context.Context) error) Task {
	return func(ctx context.Context, inv *Invocation) error {
		return f(ctx)
	}
}

// PanicError is the error reported for a task run that panicked.
type PanicError struct {
	// Value is the value passed to panic.
	Value any
	// Stack is the stack trace captured at the point of the panic.
	Stack []byte
}

// Error reports the panic value.
func (p *PanicError) Error() string {
	return fmt.Sprintf("task panicked: %v", p.Value)
}

// Unwrap returns the panic value when it is an error, so errors.Is and errors.As see through the panic.
func (p *PanicError) Unwrap() error {
	err, _ := p.Value.(error)
	return err
}
