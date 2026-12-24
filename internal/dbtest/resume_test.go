package dbtest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeff-99/crunner"
	"github.com/jeff-99/crunner/sqlstore"
)

// A backfill is cut off in the middle of its fourth window; a new scheduler on the same database resumes there.
func TestSchedulerResumesFromTheDatabase(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		db := fx.open(t)
		ctx := context.Background()
		notBefore := time.Now().Add(-10 * time.Hour).Truncate(time.Hour)
		window := func(inv *crunner.Invocation) int { return int(inv.Window().Start.Sub(notBefore) / time.Hour) }
		options := []crunner.SchedulingOption{crunner.WithID("import"), crunner.WithBackfill(), crunner.WithNotBefore(notBefore),
			crunner.WithTags(map[string]string{"tenant_id": "t1"})}

		store, err := sqlstore.New(ctx, db, fx.dialect)
		require.NoError(t, err)
		first := crunner.New(crunner.WithStateStore(store))
		require.NoError(t, first.Start(ctx))
		reached := make(chan struct{})
		var mu sync.Mutex
		var firstWindows []int
		require.NoError(t, first.RegisterTask(func(ctx context.Context, inv *crunner.Invocation) error {
			if window(inv) == 3 {
				inv.Annotate("export_id", "x-3")
				close(reached)
				<-ctx.Done()
				return ctx.Err()
			}
			mu.Lock()
			firstWindows = append(firstWindows, window(inv))
			mu.Unlock()
			return nil
		}, crunner.Every(time.Hour), options...))
		select {
		case <-reached:
		case <-time.After(30 * time.Second):
			t.Fatal("the first scheduler never reached window 3")
		}
		require.NoError(t, first.Stop(ctx))
		mu.Lock()
		assert.Equal(t, []int{0, 1, 2}, firstWindows)
		mu.Unlock()

		restarted, err := sqlstore.New(ctx, db, fx.dialect)
		require.NoError(t, err)
		second := crunner.New(crunner.WithStateStore(restarted))
		require.NoError(t, second.Start(ctx))
		resumed := make(chan int, 1)
		var once sync.Once
		require.NoError(t, second.RegisterTask(func(ctx context.Context, inv *crunner.Invocation) error {
			once.Do(func() { resumed <- window(inv) })
			return nil
		}, crunner.Every(time.Hour), options...))
		select {
		case w := <-resumed:
			assert.Equal(t, 3, w, "the cut-off window runs again")
		case <-time.After(30 * time.Second):
			t.Fatal("the second scheduler never ran")
		}
		require.NoError(t, second.Stop(ctx))

		state, found, err := restarted.Load(ctx, "import")
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, map[string]string{"tenant_id": "t1"}, state.Tags)
		assert.GreaterOrEqual(t, state.Count, 3)
		assert.GreaterOrEqual(t, count(t, db, "crunner_invocations"), 3, "invocations were logged")
	})
}
