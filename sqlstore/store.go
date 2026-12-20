// Package sqlstore is a crunner.StateStore on a relational database: PostgreSQL, SQL Server or SQLite.
//
// The host opens the database with the driver of its choice and passes the *sql.DB; this package only
// imports database/sql, so it adds no driver to the host's build:
//
//	db, _ := sql.Open("pgx", dsn)
//	store, err := sqlstore.NewPostgresStore(ctx, db)
//	scheduler := crunner.New(crunner.WithStateStore(store))
//
// # Schema
//
// New runs the store's versioned schema migrations, recorded in the <prefix>schema_migrations table: a fresh
// database gets the whole schema, an existing one only what it lacks, and a database migrated by a newer
// version is refused. Migrations need DDL rights at that moment. A host whose runtime connection has none
// runs New once with a privileged connection and uses WithoutMigrations afterwards, which only checks that
// the schema is current.
//
// Two tables hold the data: <prefix>task_state has one row per task, and <prefix>invocations one row per
// recorded invocation (tags and annotations as JSON text). Record writes both in one transaction.
// Delete removes a task's state and keeps its invocation history.
//
// # Invocation log retention
//
// The store never deletes invocations, so the table grows. Prune it yourself, for example:
//
//	DELETE FROM crunner_invocations WHERE recorded_at < <cutoff>
//
// or turn the log off with WithoutInvocationLog.
//
// # One writer per task ID
//
// Saving state is an update followed by an insert when no row existed. That is correct while a single
// scheduler writes a given task ID; two processes scheduling the same ID would overwrite each other.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jeff-99/crunner"
)

const defaultPrefix = "crunner_"

var prefixPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Option configures a Store.
type Option func(*Store)

// WithTablePrefix sets the prefix of the store's table names (default "crunner_"). It may contain only
// letters, digits and underscores, because table names cannot be passed as query parameters.
func WithTablePrefix(prefix string) Option {
	return func(s *Store) { s.prefix = prefix }
}

// WithoutInvocationLog stores only task state; no invocation rows are written.
func WithoutInvocationLog() Option {
	return func(s *Store) { s.logInvocations = false }
}

// WithoutMigrations skips running migrations: New only checks that the schema is current and returns an
// error when it is not. It needs no DDL rights.
func WithoutMigrations() Option {
	return func(s *Store) { s.runMigrations = false }
}

// Store is a crunner.StateStore on a database. It is safe for concurrent use.
type Store struct {
	db             *sql.DB
	dialect        Dialect
	prefix         string
	logInvocations bool
	runMigrations  bool

	loadSQL, updateSQL, insertStateSQL, insertInvocationSQL, deleteSQL string
}

var _ crunner.StateStore = (*Store)(nil)

// New migrates the schema (see the package documentation) and returns a store on db for the dialect.
func New(ctx context.Context, db *sql.DB, dialect Dialect, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("sqlstore: nil database")
	}
	if dialect.placeholder == nil {
		return nil, errors.New("sqlstore: unknown dialect; use Postgres, SQLServer or SQLite")
	}
	s := &Store{db: db, dialect: dialect, prefix: defaultPrefix, logInvocations: true, runMigrations: true}
	for _, opt := range opts {
		opt(s)
	}
	if !prefixPattern.MatchString(s.prefix) {
		return nil, fmt.Errorf("sqlstore: invalid table prefix %q: only letters, digits and underscores are allowed", s.prefix)
	}
	s.buildQueries()

	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// NewPostgresStore is New with the Postgres dialect.
func NewPostgresStore(ctx context.Context, db *sql.DB, opts ...Option) (*Store, error) {
	return New(ctx, db, Postgres, opts...)
}

// NewSQLServerStore is New with the SQLServer dialect.
func NewSQLServerStore(ctx context.Context, db *sql.DB, opts ...Option) (*Store, error) {
	return New(ctx, db, SQLServer, opts...)
}

// NewSQLiteStore is New with the SQLite dialect.
func NewSQLiteStore(ctx context.Context, db *sql.DB, opts ...Option) (*Store, error) {
	return New(ctx, db, SQLite, opts...)
}

func (s *Store) stateTable() string       { return s.prefix + "task_state" }
func (s *Store) invocationsTable() string { return s.prefix + "invocations" }

func (s *Store) buildQueries() {
	p := s.dialect.placeholder
	s.loadSQL = fmt.Sprintf("SELECT tags, covered_until, run_count, success_count, error_count, last_run_at, last_success_at, last_error_at, last_error FROM %s WHERE task_id = %s", s.stateTable(), p(1))
	s.updateSQL = fmt.Sprintf("UPDATE %s SET tags = %s, covered_until = %s, run_count = %s, success_count = %s, error_count = %s, last_run_at = %s, last_success_at = %s, last_error_at = %s, last_error = %s, updated_at = %s WHERE task_id = %s",
		s.stateTable(), p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11))
	s.insertStateSQL = fmt.Sprintf("INSERT INTO %s (tags, covered_until, run_count, success_count, error_count, last_run_at, last_success_at, last_error_at, last_error, updated_at, task_id) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)",
		s.stateTable(), p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11))
	s.insertInvocationSQL = fmt.Sprintf("INSERT INTO %s (task_id, tags, window_start, window_end, expected_at, outcome, error, annotations, started_at, finished_at, skipped_at, recorded_at, invocation_id, attempt, manual) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)",
		s.invocationsTable(), p(1), p(2), p(3), p(4), p(5), p(6), p(7), p(8), p(9), p(10), p(11), p(12), p(13), p(14), p(15))
	s.deleteSQL = fmt.Sprintf("DELETE FROM %s WHERE task_id = %s", s.stateTable(), p(1))
}

func encodeJSON(m map[string]string) (any, error) {
	if len(m) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func decodeJSON(src sql.NullString) (map[string]string, error) {
	if !src.Valid || src.String == "" {
		return nil, nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(src.String), &m); err != nil {
		return nil, err
	}
	return m, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Load returns the saved state of a task.
func (s *Store) Load(ctx context.Context, taskID string) (crunner.TaskState, bool, error) {
	var (
		tags                                     sql.NullString
		covered, lastRun, lastSuccess, lastError any
		runCount, successCount, errorCount       int64
		lastErrorText                            sql.NullString
	)
	err := s.db.QueryRowContext(ctx, s.loadSQL, taskID).Scan(&tags, &covered, &runCount, &successCount, &errorCount, &lastRun, &lastSuccess, &lastError, &lastErrorText)
	if errors.Is(err, sql.ErrNoRows) {
		return crunner.TaskState{}, false, nil
	}
	if err != nil {
		return crunner.TaskState{}, false, fmt.Errorf("sqlstore: load %q: %w", taskID, err)
	}

	state := crunner.TaskState{
		TaskID:    taskID,
		Count:     int(runCount),
		Succeeded: int(successCount),
		Failed:    int(errorCount),
		LastError: lastErrorText.String,
	}
	if state.Tags, err = decodeJSON(tags); err != nil {
		return crunner.TaskState{}, false, fmt.Errorf("sqlstore: load %q: tags: %w", taskID, err)
	}
	for _, f := range []struct {
		src any
		dst *time.Time
	}{{covered, &state.CoveredUntil}, {lastRun, &state.LastRun}, {lastSuccess, &state.LastSuccess}, {lastError, &state.LastFailure}} {
		if *f.dst, err = decodeTime(f.src); err != nil {
			return crunner.TaskState{}, false, fmt.Errorf("sqlstore: load %q: %w", taskID, err)
		}
	}
	return state, true, nil
}

// Record saves the task's state and, unless the log is turned off, appends the invocation, in one transaction.
func (s *Store) Record(ctx context.Context, state crunner.TaskState, inv crunner.InvocationRecord) error {
	tags, err := encodeJSON(state.Tags)
	if err != nil {
		return fmt.Errorf("sqlstore: record %q: tags: %w", state.TaskID, err)
	}
	now := s.dialect.encodeTime(time.Now())
	enc := s.dialect.encodeTime

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlstore: record %q: %w", state.TaskID, err)
	}
	defer func() { _ = tx.Rollback() }()

	args := []any{tags, enc(state.CoveredUntil), state.Count, state.Succeeded, state.Failed,
		enc(state.LastRun), enc(state.LastSuccess), enc(state.LastFailure), nullable(state.LastError), now, state.TaskID}
	res, err := tx.ExecContext(ctx, s.updateSQL, args...)
	if err != nil {
		return fmt.Errorf("sqlstore: record %q: %w", state.TaskID, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if _, err := tx.ExecContext(ctx, s.insertStateSQL, args...); err != nil {
			return fmt.Errorf("sqlstore: record %q: %w", state.TaskID, err)
		}
	}

	if s.logInvocations {
		invTags, err := encodeJSON(inv.Tags)
		if err != nil {
			return fmt.Errorf("sqlstore: record %q: tags: %w", state.TaskID, err)
		}
		annotations, err := encodeJSON(inv.Annotations)
		if err != nil {
			return fmt.Errorf("sqlstore: record %q: annotations: %w", state.TaskID, err)
		}
		_, err = tx.ExecContext(ctx, s.insertInvocationSQL, state.TaskID, invTags, enc(inv.Window.Start), enc(inv.Window.End), enc(inv.ExpectedAt),
			outcomeText(inv.Outcome), nullable(inv.Error), annotations, enc(inv.StartedAt), enc(inv.FinishedAt), enc(inv.SkippedAt), now, nullable(inv.ID), max(inv.Attempt, 1), inv.Manual)
		if err != nil {
			return fmt.Errorf("sqlstore: record %q: invocation: %w", state.TaskID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlstore: record %q: %w", state.TaskID, err)
	}
	return nil
}

// Delete removes a task's saved state and keeps its invocation history.
func (s *Store) Delete(ctx context.Context, taskID string) error {
	if _, err := s.db.ExecContext(ctx, s.deleteSQL, taskID); err != nil {
		return fmt.Errorf("sqlstore: delete %q: %w", taskID, err)
	}
	return nil
}

func outcomeText(o crunner.Outcome) string {
	switch o {
	case crunner.OutcomeSucceeded:
		return "succeeded"
	case crunner.OutcomeFailed:
		return "failed"
	case crunner.OutcomeSkipped:
		return "skipped"
	case crunner.OutcomeAbandoned:
		return "abandoned"
	default:
		return fmt.Sprintf("unknown(%d)", int(o))
	}
}
