package sqlstore

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

type stateError struct{ code string }

func (e stateError) Error() string    { return "pg error " + e.code }
func (e stateError) SQLState() string { return e.code }

type numberedError struct{ number int32 }

func (e numberedError) Error() string         { return fmt.Sprintf("mssql error %d", e.number) }
func (e numberedError) SQLErrorNumber() int32 { return e.number }

func TestSQLiteContention(t *testing.T) {
	for _, msg := range []string{
		"database is locked (5) (SQLITE_BUSY)",
		"database table is locked (6) (SQLITE_LOCKED)",
		"sqlstore: create migrations table: database is locked (5) (SQLITE_BUSY)",
	} {
		assert.True(t, sqliteContention(errors.New(msg)), msg)
	}
	for _, msg := range []string{"attempt to write a readonly database (8) (SQLITE_READONLY)", "no such table: x", "permission denied"} {
		assert.False(t, sqliteContention(errors.New(msg)), msg)
	}
}

func TestPostgresContention(t *testing.T) {
	for _, code := range []string{"40P01", "40001", "55P03", "42P07", "23505"} {
		assert.True(t, postgresContention(stateError{code}), code)
		assert.True(t, postgresContention(fmt.Errorf("wrapped: %w", stateError{code})), "wrapped "+code)
	}
	for _, code := range []string{"42501" /* insufficient_privilege */, "42P01" /* undefined_table */} {
		assert.False(t, postgresContention(stateError{code}), code)
	}
	assert.False(t, postgresContention(errors.New("connection refused")))
}

func TestSQLServerContention(t *testing.T) {
	for _, n := range []int32{1205, 1222, 2714} {
		assert.True(t, sqlServerContention(numberedError{n}), fmt.Sprint(n))
		assert.True(t, sqlServerContention(fmt.Errorf("wrapped: %w", numberedError{n})), fmt.Sprint("wrapped ", n))
	}
	for _, n := range []int32{262 /* permission denied */, 208 /* invalid object name */} {
		assert.False(t, sqlServerContention(numberedError{n}), fmt.Sprint(n))
	}
	assert.False(t, sqlServerContention(errors.New("connection refused")))
}

func TestEveryDialectClassifiesContention(t *testing.T) {
	for _, d := range []Dialect{Postgres, SQLServer, SQLite} {
		assert.NotNil(t, d.isContention, d.name)
	}
}
