package crunner

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRetryDelay(t *testing.T) {
	sec := time.Second
	tests := map[string]struct {
		p    RetryPolicy
		want []time.Duration
	}{
		"exponential": {RetryPolicy{MaxRetries: 3, InitialDelay: sec}, []time.Duration{sec, 2 * sec, 4 * sec}},
		"capped":      {RetryPolicy{MaxRetries: 4, InitialDelay: sec, Multiplier: 3, MaxDelay: 5 * sec}, []time.Duration{sec, 3 * sec, 5 * sec, 5 * sec}},
		"constant":    {RetryPolicy{MaxRetries: 3, InitialDelay: 2 * sec, Multiplier: 1}, []time.Duration{2 * sec, 2 * sec, 2 * sec}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			for i, want := range tc.want {
				assert.Equal(t, want, tc.p.delay(i+1), "retry %d", i+1)
			}
		})
	}
}

func TestPermanent(t *testing.T) {
	assert.NoError(t, Permanent(nil))

	base := errors.New("base")
	err := fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", Permanent(base)))
	assert.ErrorIs(t, err, base)
	assert.True(t, isPermanent(err))
	assert.False(t, isPermanent(base))
	assert.Equal(t, "base", Permanent(base).Error())
}

func TestRetryAfter(t *testing.T) {
	p := &RetryPolicy{MaxRetries: 2, InitialDelay: time.Second}
	now := time.Unix(100, 0)
	err := errors.New("boom")

	at, ok := p.retryAfter(1, err, now, false, now.Add(2*time.Second))
	assert.True(t, ok)
	assert.Equal(t, now.Add(time.Second), at)

	_, ok = p.retryAfter(1, err, now, false, now.Add(time.Second))
	assert.False(t, ok, "due at the deadline")
	_, ok = p.retryAfter(1, err, now, true, time.Time{})
	assert.True(t, ok, "backfilling ignores the deadline")
	_, ok = p.retryAfter(3, err, now, true, time.Time{})
	assert.False(t, ok, "no retries left")
	_, ok = p.retryAfter(1, Permanent(err), now, true, time.Time{})
	assert.False(t, ok, "permanent")
	_, ok = p.retryAfter(1, nil, now, true, time.Time{})
	assert.False(t, ok, "success")
	_, ok = (*RetryPolicy)(nil).retryAfter(1, err, now, true, time.Time{})
	assert.False(t, ok, "no policy")
}
