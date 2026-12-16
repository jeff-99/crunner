package crunner

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCompleteLeavesReplacementRegistered(t *testing.T) {
	sch := New().(*internalScheduler)
	called := false
	cb := CompletedCallback(func(context.Context, TaskInfo, CompletionReason) { called = true })
	newUnit := func() *schedulingUnit {
		su := &schedulingUnit{meta: &unitMeta{}, options: SchedulingOptions{ID: "t"}, onCompleted: &cb}
		su.publish()
		return su
	}
	old, replacement := newUnit(), newUnit()
	sch.tasks.Store("t", old)
	sch.tasks.Swap("t", replacement)

	sch.complete(old, CompletedMaxRuns)

	got, ok := sch.tasks.Load("t")
	assert.True(t, ok)
	assert.Same(t, replacement, got)
	assert.False(t, called, "no completed callback for a task that was replaced")
}
