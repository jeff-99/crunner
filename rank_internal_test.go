package crunner

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func rankUnit(prio, skips int, expected time.Time, maxDrift time.Duration, seq uint64) *schedulingUnit {
	return &schedulingUnit{
		meta:             &TriggerMetadata{ExpectedTriggerTime: expected},
		options:          SchedulingOptions{Priority: prio, MaxDrift: maxDrift},
		consecutiveSkips: skips,
		seq:              seq,
	}
}

func TestRanksBefore(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	exp := now.Add(-time.Second)

	tests := []struct {
		name string
		a, b *schedulingUnit
		want bool
	}{
		{"higher priority first", rankUnit(10, 0, exp, 30*time.Second, 2), rankUnit(0, 0, exp, 30*time.Second, 1), true},
		{"lower priority later", rankUnit(0, 0, exp, 30*time.Second, 1), rankUnit(10, 0, exp, 30*time.Second, 2), false},
		{"negative priority later", rankUnit(-1, 0, exp, 30*time.Second, 1), rankUnit(0, 0, exp, 30*time.Second, 2), false},
		{"closest to drift limit first", rankUnit(0, 0, exp, 4*time.Second, 2), rankUnit(0, 0, exp, 20*time.Second, 1), true},
		{"queued earlier first", rankUnit(0, 0, exp, 30*time.Second, 1), rankUnit(0, 0, exp, 30*time.Second, 2), true},
		{"queued later last", rankUnit(0, 0, exp, 30*time.Second, 2), rankUnit(0, 0, exp, 30*time.Second, 1), false},
		{"skip boost lifts a task above a higher priority", rankUnit(0, 4, exp, 30*time.Second, 2), rankUnit(3, 0, exp, 30*time.Second, 1), true},
		{"skip boost is capped", rankUnit(0, 8, exp, 30*time.Second, 2), rankUnit(6, 0, exp, 30*time.Second, 1), false},
		{"skip boost reaches the cap", rankUnit(0, 8, exp, 30*time.Second, 2), rankUnit(5, 0, exp, 4*time.Second, 1), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ranksBefore(tc.a, tc.b))
		})
	}
}
