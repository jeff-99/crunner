package crunner

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestScheduleValidate(t *testing.T) {
	parsed, err := parseCron("* * * * *", false)
	assert.NoError(t, err)

	assert.NoError(t, Every(time.Second).validate())
	assert.Error(t, Every(0).validate())
	assert.Error(t, Every(-time.Second).validate())

	assert.NoError(t, CronSchedule{parsed: parsed}.validate())
	assert.Error(t, CronSchedule{}.validate(), "zero-value cron schedule must be rejected")

	assert.NoError(t, At(time.Now()).validate())
	assert.Error(t, OnceSchedule{}.validate())
}

func TestCronNextReportsAnErrorWhenNothingMatches(t *testing.T) {
	parsed, err := parseCron("0 0 29 2 *", false)
	assert.NoError(t, err)
	schedule := CronSchedule{Spec: "0 0 29 2 *", Location: time.UTC, parsed: parsed}

	// 2100 is not a leap year, so no 29 February falls within the five years the parser searches.
	from := time.Date(2096, 3, 1, 0, 0, 0, 0, time.UTC)
	next, err := schedule.Next(context.Background(), from, nil)
	assert.Error(t, err)
	assert.True(t, next.IsZero())
	assert.ErrorContains(t, err, "0 0 29 2 *")
}
