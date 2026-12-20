package sqlstore

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Dialect describes how one database differs from the others: placeholders, column types, time storage
// and create-if-missing DDL. Use one of Postgres, SQLServer or SQLite.
type Dialect struct {
	name string
	// placeholder returns the n-th (1-based) query parameter.
	placeholder func(n int) string
	// types
	timeType, textType, keyType, bigintType, idColumn string
	// createMigrationsTable returns the statement that creates the migrations table when it is missing.
	createMigrationsTable func(table, timeType string) string
	// encodeTime converts a time to a query argument; a zero time becomes NULL.
	encodeTime func(t time.Time) any
	// isContention reports whether err is a failure that another instance's concurrent work causes and
	// that goes away by itself, such as a lock or a lost race to create a table, so that it is worth waiting
	// for. Other errors, for example missing privileges, are permanent.
	isContention func(err error) bool
}

// String returns the dialect's name, such as "postgres".
func (d Dialect) String() string { return d.name }

var (
	// Postgres is the PostgreSQL dialect.
	Postgres = Dialect{
		name:        "postgres",
		placeholder: func(n int) string { return fmt.Sprintf("$%d", n) },
		timeType:    "TIMESTAMPTZ",
		textType:    "TEXT",
		keyType:     "TEXT",
		bigintType:  "BIGINT",
		idColumn:    "id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY",
		createMigrationsTable: func(table, timeType string) string {
			return fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (version INTEGER PRIMARY KEY, applied_at %s NOT NULL)", table, timeType)
		},
		encodeTime:   encodeUTC,
		isContention: postgresContention,
	}

	// SQLServer is the Microsoft SQL Server dialect.
	SQLServer = Dialect{
		name:        "sqlserver",
		placeholder: func(n int) string { return fmt.Sprintf("@p%d", n) },
		timeType:    "DATETIME2(6)",
		textType:    "NVARCHAR(MAX)",
		keyType:     "NVARCHAR(255)",
		bigintType:  "BIGINT",
		idColumn:    "id BIGINT IDENTITY(1,1) PRIMARY KEY",
		createMigrationsTable: func(table, timeType string) string {
			return fmt.Sprintf("IF OBJECT_ID(N'%s', N'U') IS NULL CREATE TABLE %s (version INT PRIMARY KEY, applied_at %s NOT NULL)", table, table, timeType)
		},
		encodeTime:   encodeUTC,
		isContention: sqlServerContention,
	}

	// SQLite is the SQLite dialect. Times are stored as fixed-width RFC 3339 text in UTC.
	SQLite = Dialect{
		name:        "sqlite",
		placeholder: func(int) string { return "?" },
		timeType:    "TEXT",
		textType:    "TEXT",
		keyType:     "TEXT",
		bigintType:  "INTEGER",
		idColumn:    "id INTEGER PRIMARY KEY AUTOINCREMENT",
		createMigrationsTable: func(table, timeType string) string {
			return fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (version INTEGER PRIMARY KEY, applied_at %s NOT NULL)", table, timeType)
		},
		encodeTime: func(t time.Time) any {
			if t.IsZero() {
				return nil
			}
			return t.UTC().Format(sqliteTimeLayout)
		},
		isContention: sqliteContention,
	}
)

// sqliteContention recognises the errors SQLite returns while another connection holds a lock or is
// changing the schema, including the "busy" error it returns at once, without waiting for the busy
// timeout, when a read transaction cannot be upgraded to a write.
func sqliteContention(err error) bool {
	msg := err.Error()
	for _, marker := range []string{"SQLITE_BUSY", "SQLITE_LOCKED", "database is locked", "database table is locked"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// postgresContention recognises deadlocks, serialization failures and lock timeouts, and the errors that
// concurrent CREATE TABLE IF NOT EXISTS statements produce when they lose the race: duplicate_table and
// a unique violation in the catalog.
func postgresContention(err error) bool {
	var coded interface{ SQLState() string }
	if !errors.As(err, &coded) {
		return false
	}
	switch coded.SQLState() {
	case "40P01", "40001", "55P03", "42P07", "23505":
		return true
	}
	return false
}

// sqlServerContention recognises a deadlock victim (1205), a lock timeout (1222) and an object that already
// exists (2714), which concurrent create statements produce.
func sqlServerContention(err error) bool {
	var numbered interface{ SQLErrorNumber() int32 }
	if !errors.As(err, &numbered) {
		return false
	}
	switch numbered.SQLErrorNumber() {
	case 1205, 1222, 2714:
		return true
	}
	return false
}

// sqliteTimeLayout has a fixed width, so the stored text sorts like the times it stands for.
const sqliteTimeLayout = "2006-01-02T15:04:05.000000000Z"

func encodeUTC(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

// decodeTime reads a time column; NULL is the zero time. Drivers return time.Time, text or bytes.
func decodeTime(src any) (time.Time, error) {
	switch v := src.(type) {
	case nil:
		return time.Time{}, nil
	case time.Time:
		return v.UTC(), nil
	case string:
		return parseTime(v)
	case []byte:
		return parseTime(string(v))
	default:
		return time.Time{}, fmt.Errorf("sqlstore: unexpected time value of type %T", src)
	}
}

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("sqlstore: invalid time %q: %w", s, err)
	}
	return t.UTC(), nil
}

// migrationOneStatements is the schema of version 1 for the dialect, with table names built from prefix.
func (d Dialect) migrationOneStatements(prefix string) []string {
	state := prefix + "task_state"
	inv := prefix + "invocations"
	return []string{
		fmt.Sprintf(`CREATE TABLE %s (
	task_id %s NOT NULL PRIMARY KEY,
	tags %s NULL,
	covered_until %s NULL,
	run_count %s NOT NULL,
	success_count %s NOT NULL,
	error_count %s NOT NULL,
	last_run_at %s NULL,
	last_success_at %s NULL,
	last_error_at %s NULL,
	last_error %s NULL,
	updated_at %s NOT NULL
)`, state, d.keyType, d.textType, d.timeType, d.bigintType, d.bigintType, d.bigintType, d.timeType, d.timeType, d.timeType, d.textType, d.timeType),
		fmt.Sprintf(`CREATE TABLE %s (
	%s,
	task_id %s NOT NULL,
	tags %s NULL,
	window_start %s NULL,
	window_end %s NULL,
	expected_at %s NULL,
	outcome %s NOT NULL,
	error %s NULL,
	annotations %s NULL,
	started_at %s NULL,
	finished_at %s NULL,
	skipped_at %s NULL,
	recorded_at %s NOT NULL
)`, inv, d.idColumn, d.keyType, d.textType, d.timeType, d.timeType, d.timeType, d.textType, d.textType, d.textType, d.timeType, d.timeType, d.timeType, d.timeType),
		fmt.Sprintf("CREATE INDEX %sinvocations_task_window ON %s (task_id, window_start)", prefix, inv),
	}
}

// migrationTwoStatements adds the invocation ID and attempt number to the invocation log. Rows from before
// have no invocation ID and attempt 1.
func (d Dialect) migrationTwoStatements(prefix string) []string {
	inv := prefix + "invocations"
	add := "ADD COLUMN"
	if d.name == "sqlserver" {
		add = "ADD"
	}
	idType := "VARCHAR(64)"
	if d.name == "sqlserver" {
		idType = "NVARCHAR(64)"
	}
	return []string{
		fmt.Sprintf("ALTER TABLE %s %s invocation_id %s NULL", inv, add, idType),
		fmt.Sprintf("ALTER TABLE %s %s attempt INT NOT NULL DEFAULT 1", inv, add),
		fmt.Sprintf("CREATE INDEX %sinvocations_task_invocation ON %s (task_id, invocation_id)", prefix, inv),
	}
}

// migrationThreeStatements adds the flag that marks invocations started by Scheduler.RunNow to the invocation
// log. Rows from before are not manual.
func (d Dialect) migrationThreeStatements(prefix string) []string {
	add, column := "ADD COLUMN", "manual BOOLEAN NOT NULL DEFAULT FALSE"
	switch d.name {
	case "sqlserver":
		add, column = "ADD", "manual BIT NOT NULL DEFAULT 0"
	case "sqlite":
		column = "manual INTEGER NOT NULL DEFAULT 0"
	}
	return []string{fmt.Sprintf("ALTER TABLE %sinvocations %s %s", prefix, add, column)}
}
