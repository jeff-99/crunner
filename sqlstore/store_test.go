package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeff-99/crunner"
)

func newStore(t *testing.T, fx fixture, opts ...Option) (*Store, *sql.DB) {
	t.Helper()
	db := fx.open(t)
	store, err := New(context.Background(), db, fx.dialect, opts...)
	require.NoError(t, err)
	return store, db
}

func at(sec int, micro int) time.Time {
	return time.Date(2026, 1, 1, 10, 0, sec, micro*1000, time.UTC)
}

func sameState(t *testing.T, want, got crunner.TaskState) {
	t.Helper()
	assert.Equal(t, want.TaskID, got.TaskID)
	assert.Equal(t, want.Tags, got.Tags)
	assert.Equal(t, want.Count, got.Count)
	assert.Equal(t, want.Succeeded, got.Succeeded)
	assert.Equal(t, want.Failed, got.Failed)
	assert.Equal(t, want.LastError, got.LastError)
	for name, pair := range map[string][2]time.Time{
		"CoveredUntil": {want.CoveredUntil, got.CoveredUntil},
		"LastRun":      {want.LastRun, got.LastRun},
		"LastSuccess":  {want.LastSuccess, got.LastSuccess},
		"LastFailure":  {want.LastFailure, got.LastFailure},
	} {
		assert.True(t, pair[0].Equal(pair[1]), "%s: want %s, got %s", name, pair[0], pair[1])
		assert.True(t, pair[1].IsZero() || pair[1].Location() == time.UTC, "%s is returned in UTC", name)
	}
}

func count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&n))
	return n
}

func TestRoundTrip(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, _ := newStore(t, fx)
		ctx := context.Background()
		state := crunner.TaskState{
			TaskID:       "import",
			Tags:         map[string]string{"tenant_id": "t1"},
			CoveredUntil: at(0, 123456),
			Count:        3,
			Succeeded:    2,
			Failed:       1,
			LastRun:      at(5, 654321),
			LastSuccess:  at(4, 1),
			LastFailure:  at(5, 654321),
			LastError:    "boom",
		}
		require.NoError(t, store.Record(ctx, state, crunner.InvocationRecord{TaskID: "import", Outcome: crunner.OutcomeFailed}))
		got, found, err := store.Load(ctx, "import")
		require.NoError(t, err)
		require.True(t, found)
		sameState(t, state, got)

		// Saving again updates the same row.
		state.Count = 4
		state.LastError = ""
		require.NoError(t, store.Record(ctx, state, crunner.InvocationRecord{TaskID: "import"}))
		got, _, err = store.Load(ctx, "import")
		require.NoError(t, err)
		sameState(t, state, got)
	})
}

func TestZeroTimesAndUnknownTask(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, _ := newStore(t, fx)
		ctx := context.Background()
		_, found, err := store.Load(ctx, "nobody")
		require.NoError(t, err)
		assert.False(t, found)

		state := crunner.TaskState{TaskID: "t", CoveredUntil: at(1, 0), Count: 1, Succeeded: 1, LastRun: at(1, 0)}
		require.NoError(t, store.Record(ctx, state, crunner.InvocationRecord{TaskID: "t"}))
		got, found, err := store.Load(ctx, "t")
		require.NoError(t, err)
		require.True(t, found)
		assert.True(t, got.LastFailure.IsZero())
		assert.Empty(t, got.Tags)
		assert.Empty(t, got.LastError)
	})
}

func TestInvocationIsStored(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		inv := crunner.InvocationRecord{
			TaskID:      "t",
			Tags:        map[string]string{"tenant_id": "t1"},
			Window:      crunner.Window{Start: at(10, 0), End: at(20, 0)},
			ExpectedAt:  at(20, 0),
			Outcome:     crunner.OutcomeFailed,
			Error:       "boom",
			Annotations: map[string]string{"export_id": "x-1"},
			StartedAt:   at(20, 0),
			FinishedAt:  at(22, 0),
		}
		require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t", Tags: inv.Tags}, inv))

		var task, outcome, errText, tags, annotations string
		var ws, we any
		require.NoError(t, db.QueryRow("SELECT task_id, outcome, error, tags, annotations, window_start, window_end FROM crunner_invocations").Scan(&task, &outcome, &errText, &tags, &annotations, &ws, &we))
		assert.Equal(t, "t", task)
		assert.Equal(t, "failed", outcome)
		assert.Equal(t, "boom", errText)
		assert.JSONEq(t, `{"tenant_id":"t1"}`, tags)
		assert.JSONEq(t, `{"export_id":"x-1"}`, annotations)
		start, err := decodeTime(ws)
		require.NoError(t, err)
		end, err := decodeTime(we)
		require.NoError(t, err)
		assert.True(t, at(10, 0).Equal(start))
		assert.True(t, at(20, 0).Equal(end))
	})
}

func TestInvocationLogCanBeTurnedOff(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx, WithoutInvocationLog())
		require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t", CoveredUntil: at(1, 0)}, crunner.InvocationRecord{TaskID: "t"}))
		assert.Equal(t, 0, count(t, db, "crunner_invocations"))
		_, found, err := store.Load(context.Background(), "t")
		require.NoError(t, err)
		assert.True(t, found)
	})
}

func TestDeleteKeepsHistory(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		ctx := context.Background()
		for i := 0; i < 3; i++ {
			require.NoError(t, store.Record(ctx, crunner.TaskState{TaskID: "t", Count: i + 1, CoveredUntil: at(i, 0)}, crunner.InvocationRecord{TaskID: "t"}))
		}
		require.NoError(t, store.Delete(ctx, "t"))
		_, found, err := store.Load(ctx, "t")
		require.NoError(t, err)
		assert.False(t, found)
		assert.Equal(t, 3, count(t, db, "crunner_invocations"))
		require.NoError(t, store.Delete(ctx, "t"), "deleting again is not an error")
	})
}

func TestCancelledContext(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, _ := newStore(t, fx)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _, err := store.Load(ctx, "t")
		assert.Error(t, err)
		assert.Error(t, store.Record(ctx, crunner.TaskState{TaskID: "t"}, crunner.InvocationRecord{}))
		assert.Error(t, store.Delete(ctx, "t"))
	})
}

func TestRecordIsAtomic(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		ctx := context.Background()
		first := crunner.TaskState{TaskID: "t", Count: 1, CoveredUntil: at(1, 0)}
		require.NoError(t, store.Record(ctx, first, crunner.InvocationRecord{TaskID: "t"}))

		_, err := db.Exec("DROP TABLE crunner_invocations")
		require.NoError(t, err)
		err = store.Record(ctx, crunner.TaskState{TaskID: "t", Count: 2, CoveredUntil: at(2, 0)}, crunner.InvocationRecord{TaskID: "t"})
		assert.Error(t, err)

		got, found, err := store.Load(ctx, "t")
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, 1, got.Count, "the failed record left the old state in place")
	})
}

func TestTablePrefix(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		_, db := newStore(t, fx, WithTablePrefix("jobs_"))
		for _, table := range []string{"jobs_task_state", "jobs_invocations", "jobs_schema_migrations"} {
			assert.NotPanics(t, func() { count(t, db, table) }, table)
		}
	})
}

func TestUnsafePrefixIsRejected(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		db := fx.open(t)
		for _, prefix := range []string{"x; DROP TABLE y", "", "a-b", "a b", "t.x"} {
			store, err := New(context.Background(), db, fx.dialect, WithTablePrefix(prefix))
			assert.Error(t, err, prefix)
			assert.Nil(t, store)
		}
	})
}

func TestShortcutConstructor(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		db := fx.open(t)
		store, err := fx.shortcut(context.Background(), db)
		require.NoError(t, err)
		assert.Equal(t, fx.dialect.name, store.dialect.name)
		require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t", Count: 1}, crunner.InvocationRecord{TaskID: "t"}))
		_, found, err := store.Load(context.Background(), "t")
		require.NoError(t, err)
		assert.True(t, found)
	})
}

func TestNoDDLRights(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		if fx.limited == nil {
			t.Skip("no limited connection for this dialect")
		}
		db := fx.limited(t)
		started := time.Now()
		store, err := New(context.Background(), db, fx.dialect)
		assert.Error(t, err)
		assert.Nil(t, store)
		assert.Less(t, time.Since(started), 2*time.Second, "a permanent failure is not waited out")
	})
}

func TestContentionOutlastingTheContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.db")
	dsn := "file:" + path + "?_pragma=busy_timeout(50)&_pragma=journal_mode(WAL)"
	holder, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { holder.Close() })
	conn, err := holder.Conn(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	_, err = conn.ExecContext(context.Background(), "BEGIN IMMEDIATE")
	require.NoError(t, err)

	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	store, err := New(ctx, db, SQLite)
	assert.Nil(t, store)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ErrorContains(t, err, "create migrations table")
}

func appliedVersions(t *testing.T, db *sql.DB, table string) []int {
	t.Helper()
	rows, err := db.Query("SELECT version FROM " + table)
	require.NoError(t, err)
	defer rows.Close()
	var vs []int
	for rows.Next() {
		var v int
		require.NoError(t, rows.Scan(&v))
		vs = append(vs, v)
	}
	sort.Ints(vs)
	return vs
}

func TestFreshDatabaseGetsTheWholeSchema(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		_, db := newStore(t, fx)
		assert.Equal(t, []int{1, 2, 3}, appliedVersions(t, db, "crunner_schema_migrations"))
		count(t, db, "crunner_task_state")
		count(t, db, "crunner_invocations")
	})
}

func TestExistingSchemaIsKept(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t", Count: 7, CoveredUntil: at(1, 0)}, crunner.InvocationRecord{TaskID: "t"}))

		again, err := New(context.Background(), db, fx.dialect)
		require.NoError(t, err)
		got, found, err := again.Load(context.Background(), "t")
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, 7, got.Count)
		assert.Equal(t, []int{1, 2, 3}, appliedVersions(t, db, "crunner_schema_migrations"))
	})
}

// withExtraMigration adds a migration after the library's own for the duration of a test.
func withExtraMigration(t *testing.T) {
	t.Helper()
	saved := migrations
	migrations = append(append([]migration(nil), migrations...), migration{
		version: latestVersion() + 1,
		statements: func(d Dialect, prefix string) []string {
			return []string{fmt.Sprintf("CREATE TABLE %sextra (x %s NOT NULL PRIMARY KEY)", prefix, d.keyType)}
		},
	})
	t.Cleanup(func() { migrations = saved })
}

func TestPendingMigrationIsApplied(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t", Count: 7, CoveredUntil: at(1, 0)}, crunner.InvocationRecord{TaskID: "t"}))

		withExtraMigration(t)
		upgraded, err := New(context.Background(), db, fx.dialect)
		require.NoError(t, err)
		assert.Equal(t, []int{1, 2, 3, 4}, appliedVersions(t, db, "crunner_schema_migrations"))
		count(t, db, "crunner_extra")
		got, found, err := upgraded.Load(context.Background(), "t")
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, 7, got.Count, "data survives the migration")
	})
}

func TestSchemaFromANewerVersionIsRefused(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		_, db := newStore(t, fx)
		insert := fmt.Sprintf("INSERT INTO crunner_schema_migrations (version, applied_at) VALUES (99, %s)", fx.dialect.placeholder(1))
		_, err := db.Exec(insert, fx.dialect.encodeTime(time.Now()))
		require.NoError(t, err)

		store, err := New(context.Background(), db, fx.dialect)
		assert.Error(t, err)
		assert.Nil(t, store)
		assert.Contains(t, err.Error(), "newer version")
		assert.Equal(t, []int{1, 2, 3, 99}, appliedVersions(t, db, "crunner_schema_migrations"))
	})
}

func TestConcurrentStartup(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		db := fx.open(t)
		var wg sync.WaitGroup
		errs := make([]error, 5)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = New(context.Background(), db, fx.dialect)
			}()
		}
		wg.Wait()
		for _, err := range errs {
			assert.NoError(t, err)
		}
		assert.Equal(t, []int{1, 2, 3}, appliedVersions(t, db, "crunner_schema_migrations"))
	})
}

func TestWithoutMigrations(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		_, db := newStore(t, fx)
		store, err := New(context.Background(), db, fx.dialect, WithoutMigrations())
		require.NoError(t, err, "current schema")
		require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t"}, crunner.InvocationRecord{TaskID: "t"}))

		empty := fx.open(t)
		store, err = New(context.Background(), empty, fx.dialect, WithoutMigrations())
		assert.Error(t, err, "outdated schema")
		assert.Nil(t, store)
		_, err = empty.Query("SELECT 1 FROM crunner_task_state")
		assert.Error(t, err, "no table was created")

		withExtraMigration(t)
		store, err = New(context.Background(), db, fx.dialect, WithoutMigrations())
		assert.Error(t, err, "a missing migration")
		assert.Nil(t, store)
	})
}

func TestNilArguments(t *testing.T) {
	_, err := New(context.Background(), nil, SQLite)
	assert.Error(t, err)
	_, err = New(context.Background(), &sql.DB{}, Dialect{})
	assert.Error(t, err)
	assert.False(t, errors.Is(err, context.Canceled))
}

func TestAttemptsGroupedByInvocation(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		for attempt := 1; attempt <= 3; attempt++ {
			outcome := crunner.OutcomeFailed
			if attempt == 3 {
				outcome = crunner.OutcomeSucceeded
			}
			rec := crunner.InvocationRecord{TaskID: "t", ID: "inv-1", Attempt: attempt, Outcome: outcome}
			require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t"}, rec))
		}
		rows, err := db.Query("SELECT invocation_id, attempt FROM crunner_invocations ORDER BY attempt")
		require.NoError(t, err)
		defer rows.Close()
		var attempts []int
		for rows.Next() {
			var id string
			var attempt int
			require.NoError(t, rows.Scan(&id, &attempt))
			assert.Equal(t, "inv-1", id)
			attempts = append(attempts, attempt)
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, []int{1, 2, 3}, attempts)
	})
}

func TestExistingRowsAfterUpgrade(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		db := fx.open(t)
		ctx := context.Background()
		_, err := db.ExecContext(ctx, fx.dialect.createMigrationsTable("crunner_schema_migrations", fx.dialect.timeType))
		require.NoError(t, err)
		for _, stmt := range fx.dialect.migrationOneStatements("crunner_") {
			_, err := db.ExecContext(ctx, stmt)
			require.NoError(t, err)
		}
		insert := fmt.Sprintf("INSERT INTO crunner_schema_migrations (version, applied_at) VALUES (1, %s)", fx.dialect.placeholder(1))
		_, err = db.ExecContext(ctx, insert, fx.dialect.encodeTime(time.Now()))
		require.NoError(t, err)
		p := fx.dialect.placeholder
		_, err = db.ExecContext(ctx, fmt.Sprintf("INSERT INTO crunner_invocations (task_id, outcome, recorded_at) VALUES (%s, %s, %s)", p(1), p(2), p(3)),
			"t", "succeeded", fx.dialect.encodeTime(time.Now()))
		require.NoError(t, err)

		_, err = New(ctx, db, fx.dialect)
		require.NoError(t, err)
		assert.Equal(t, []int{1, 2, 3}, appliedVersions(t, db, "crunner_schema_migrations"))
		var id sql.NullString
		var attempt int
		require.NoError(t, db.QueryRow("SELECT invocation_id, attempt FROM crunner_invocations").Scan(&id, &attempt))
		assert.False(t, id.Valid)
		assert.Equal(t, 1, attempt)
		var manual bool
		require.NoError(t, db.QueryRow("SELECT manual FROM crunner_invocations").Scan(&manual))
		assert.False(t, manual, "rows from before the flag are kept and are not manual")
	})
}

func TestManualInvocationIsStored(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		for i, manual := range []bool{true, false} {
			rec := crunner.InvocationRecord{TaskID: "t", ID: fmt.Sprintf("inv-%d", i), Attempt: 1, Outcome: crunner.OutcomeSucceeded, Manual: manual}
			require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t"}, rec))
		}
		for id, want := range map[string]bool{"inv-0": true, "inv-1": false} {
			var manual bool
			require.NoError(t, db.QueryRow(fmt.Sprintf("SELECT manual FROM crunner_invocations WHERE invocation_id = '%s'", id)).Scan(&manual))
			assert.Equal(t, want, manual, id)
		}
	})
}

func TestConcurrentStartupIsReliableOnSQLite(t *testing.T) {
	fx := sqliteFixture()
	for round := 0; round < 100; round++ {
		db := fx.open(t)
		var wg sync.WaitGroup
		errs := make([]error, 5)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = New(context.Background(), db, fx.dialect)
			}()
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err, "round %d", round)
		}
	}
}

func TestAbandonedInvocationIsStored(t *testing.T) {
	forEachDialect(t, func(t *testing.T, fx fixture) {
		store, db := newStore(t, fx)
		inv := crunner.InvocationRecord{
			TaskID:     "t",
			ID:         "inv-1",
			Attempt:    2,
			Window:     crunner.Window{Start: at(10, 0), End: at(20, 0)},
			ExpectedAt: at(20, 0),
			Outcome:    crunner.OutcomeAbandoned,
			Error:      "boom",
		}
		require.NoError(t, store.Record(context.Background(), crunner.TaskState{TaskID: "t", Count: 1, Failed: 1}, inv))

		var outcome, errText string
		var attempt int
		var started, finished any
		require.NoError(t, db.QueryRow("SELECT outcome, error, attempt, started_at, finished_at FROM crunner_invocations WHERE invocation_id = 'inv-1'").Scan(&outcome, &errText, &attempt, &started, &finished))
		assert.Equal(t, "abandoned", outcome)
		assert.Equal(t, "boom", errText)
		assert.Equal(t, 2, attempt)
		assert.Nil(t, started, "nothing ran, so there is no start time")
		assert.Nil(t, finished, "nothing ran, so there is no finish time")
	})
}
