package crunner

import (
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
