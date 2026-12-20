package crunner

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStatusPrecedence(t *testing.T) {
	scheduled := time.Now().Add(time.Minute)
	problem := errors.New("problem")
	tests := []struct {
		name string
		unit *schedulingUnit
		want TaskStatus
	}{
		{"nothing set", &schedulingUnit{}, StatusIdle},
		{"scheduled", &schedulingUnit{nextRun: scheduled}, StatusWaiting},
		{"problem", &schedulingUnit{problem: problem}, StatusStalled},
		{"problem beats scheduled", &schedulingUnit{problem: problem, nextRun: scheduled}, StatusStalled},
		{"suspended beats problem", &schedulingUnit{suspended: true, problem: problem}, StatusSuspended},
		{"queued beats suspended", &schedulingUnit{queued: true, suspended: true}, StatusQueued},
		{"running beats queued", &schedulingUnit{running: true, queued: true, suspended: true, problem: problem, nextRun: scheduled}, StatusRunning},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.unit.status(), tc.name)
	}
}
