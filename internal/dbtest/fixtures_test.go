// Package dbtest runs sqlstore against real databases. It is a module of its own so that the drivers and
// testcontainers stay out of the go.mod that users of crunner inherit.
package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/microsoft/go-mssqldb"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mssql"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	_ "modernc.org/sqlite"

	"github.com/jeff-99/crunner/sqlstore"
)

// Environment variables of the container-backed tests (PostgreSQL and SQL Server):
//
//	CRUNNER_TEST_NO_DOCKER=1   skip them, as does `go test -short`
//	CRUNNER_REQUIRE_DOCKER=1   fail instead of skipping when a container cannot be started; CI sets it
//
// Without either variable the tests run when Docker is available and are skipped when it is not.

// fixture is one database under test. open returns a connection to a new, empty database; limited returns
// a connection to a new empty database whose user may not create tables, or nil when that is not set up.
type fixture struct {
	name    string
	dialect sqlstore.Dialect
	open    func(t *testing.T) *sql.DB
	limited func(t *testing.T) *sql.DB
	// shortcut is the dialect's constructor shortcut.
	shortcut func(ctx context.Context, db *sql.DB, opts ...sqlstore.Option) (*sqlstore.Store, error)
}

var dbCounter atomic.Int64

func sqliteDSN(path, extra string) string {
	return "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)" + extra
}

func sqliteFixture() fixture {
	return fixture{
		name:     "sqlite",
		dialect:  sqlstore.SQLite,
		shortcut: sqlstore.NewSQLiteStore,
		open: func(t *testing.T) *sql.DB {
			path := filepath.Join(t.TempDir(), "state.db")
			db, err := sql.Open("sqlite", sqliteDSN(path, ""))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			return db
		},
		limited: func(t *testing.T) *sql.DB {
			path := filepath.Join(t.TempDir(), "readonly.db")
			seed, err := sql.Open("sqlite", sqliteDSN(path, ""))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := seed.Exec("CREATE TABLE seed (x INTEGER)"); err != nil {
				t.Fatal(err)
			}
			seed.Close()
			db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(10000)")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			return db
		},
	}
}

type container struct {
	once sync.Once
	dsn  string
	err  error
	stop func()
}

var (
	pgContainer  container
	msContainer  container
	stopContains []func()
	stopMu       sync.Mutex
)

func registerStop(f func()) {
	stopMu.Lock()
	defer stopMu.Unlock()
	stopContains = append(stopContains, f)
}

// TestMain stops the containers that were started.
func TestMain(m *testing.M) {
	code := m.Run()
	stopMu.Lock()
	for _, f := range stopContains {
		f()
	}
	stopMu.Unlock()
	os.Exit(code)
}

func (c *container) start(t *testing.T, run func(ctx context.Context) (string, func(), error)) string {
	t.Helper()
	if testing.Short() || os.Getenv("CRUNNER_TEST_NO_DOCKER") != "" {
		t.Skip("container tests are skipped (short mode or CRUNNER_TEST_NO_DOCKER)")
	}
	c.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		c.dsn, c.stop, c.err = run(ctx)
		if c.stop != nil {
			registerStop(c.stop)
		}
	})
	if c.err != nil {
		failOrSkip(t, "container is not available: %v", c.err)
	}
	return c.dsn
}

// reporter is the part of testing.TB that failOrSkip uses, so that it can be tested with a fake.
type reporter interface {
	Helper()
	Fatalf(format string, args ...any)
	Skipf(format string, args ...any)
}

// failOrSkip reports that a container could not be started: as a failure when CRUNNER_REQUIRE_DOCKER is set,
// so that CI cannot pass without having run the container-backed tests, and otherwise as a skip.
func failOrSkip(t reporter, format string, args ...any) {
	t.Helper()
	if os.Getenv("CRUNNER_REQUIRE_DOCKER") != "" {
		t.Fatalf(format, args...)
		return
	}
	t.Skipf(format, args...)
}

func withDatabase(t *testing.T, dsn, name string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

func postgresFixture() fixture {
	adminDSN := func(t *testing.T) string {
		return pgContainer.start(t, func(ctx context.Context) (string, func(), error) {
			c, err := postgres.Run(ctx, "postgres:16", postgres.WithDatabase("postgres"), postgres.WithUsername("crunner"), postgres.WithPassword("crunner"), postgres.BasicWaitStrategies())
			if err != nil {
				return "", nil, err
			}
			dsn, err := c.ConnectionString(ctx, "sslmode=disable")
			return dsn, func() { _ = testcontainers.TerminateContainer(c) }, err
		})
	}
	newDatabase := func(t *testing.T) (admin *sql.DB, name, dsn string) {
		dsn = adminDSN(t)
		admin, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { admin.Close() })
		name = fmt.Sprintf("t%d", dbCounter.Add(1))
		if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
			t.Fatal(err)
		}
		return admin, name, dsn
	}
	return fixture{
		name:     "postgres",
		dialect:  sqlstore.Postgres,
		shortcut: sqlstore.NewPostgresStore,
		open: func(t *testing.T) *sql.DB {
			_, name, dsn := newDatabase(t)
			db, err := sql.Open("pgx", withDatabase(t, dsn, name))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			return db
		},
		limited: func(t *testing.T) *sql.DB {
			_, name, dsn := newDatabase(t)
			owner, err := sql.Open("pgx", withDatabase(t, dsn, name))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { owner.Close() })
			role := "limited_" + name
			for _, stmt := range []string{
				"CREATE ROLE " + role + " LOGIN PASSWORD 'limited'",
				"REVOKE ALL ON SCHEMA public FROM PUBLIC",
				"GRANT USAGE ON SCHEMA public TO " + role,
			} {
				if _, err := owner.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			u, _ := url.Parse(withDatabase(t, dsn, name))
			u.User = url.UserPassword(role, "limited")
			db, err := sql.Open("pgx", u.String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			return db
		},
	}
}

func sqlserverFixture() fixture {
	return fixture{
		name:     "sqlserver",
		dialect:  sqlstore.SQLServer,
		shortcut: sqlstore.NewSQLServerStore,
		open: func(t *testing.T) *sql.DB {
			dsn := msContainer.start(t, func(ctx context.Context) (string, func(), error) {
				c, err := mssql.Run(ctx, "mcr.microsoft.com/mssql/server:2022-latest", mssql.WithAcceptEULA(), mssql.WithPassword("Str0ng!Passw0rd"))
				if err != nil {
					return "", nil, err
				}
				dsn, err := c.ConnectionString(ctx, "encrypt=disable")
				return dsn, func() { _ = testcontainers.TerminateContainer(c) }, err
			})
			admin, err := sql.Open("sqlserver", dsn)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { admin.Close() })
			name := fmt.Sprintf("t%d", dbCounter.Add(1))
			if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(dsn)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			q.Set("database", name)
			u.RawQuery = q.Encode()
			db, err := sql.Open("sqlserver", u.String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			return db
		},
	}
}

func allFixtures() []fixture {
	return []fixture{sqliteFixture(), postgresFixture(), sqlserverFixture()}
}

// placeholder and timeArg write the few statements the tests run themselves.
func (f fixture) placeholder(n int) string {
	switch f.name {
	case "postgres":
		return fmt.Sprintf("$%d", n)
	case "sqlserver":
		return fmt.Sprintf("@p%d", n)
	}
	return "?"
}

func (f fixture) timeArg(t time.Time) any {
	if f.name == "sqlite" {
		return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
	}
	return t.UTC()
}

// forEachDialect runs a test against every available database.
func forEachDialect(t *testing.T, f func(t *testing.T, fx fixture)) {
	for _, fx := range allFixtures() {
		t.Run(fx.name, func(t *testing.T) { f(t, fx) })
	}
}
