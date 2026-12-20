package sqlstore

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// migration is one versioned schema change. Statements are built per dialect from the table prefix.
type migration struct {
	version    int
	statements func(d Dialect, prefix string) []string
}

// migrations is the ordered list of schema changes. A migration is never edited once released: a schema
// change is a new migration with the next version.
var migrations = []migration{
	{version: 1, statements: func(d Dialect, prefix string) []string { return d.migrationOneStatements(prefix) }},
	{version: 2, statements: func(d Dialect, prefix string) []string { return d.migrationTwoStatements(prefix) }},
	{version: 3, statements: func(d Dialect, prefix string) []string { return d.migrationThreeStatements(prefix) }},
}

func latestVersion() int { return migrations[len(migrations)-1].version }

func (s *Store) migrationsTable() string { return s.prefix + "schema_migrations" }

// migrate brings the schema up to date, or only checks that it is current when migrations are disabled.
func (s *Store) migrate(ctx context.Context) error {
	if !s.runMigrations {
		return s.checkSchema(ctx)
	}

	err := s.waitOutContention(ctx, "create migrations table", func() error {
		_, err := s.db.ExecContext(ctx, s.dialect.createMigrationsTable(s.migrationsTable(), s.dialect.timeType))
		if err != nil {
			// Several instances can race to create the table; it is fine if it exists now.
			if _, readErr := s.applied(ctx); readErr == nil {
				return nil
			}
		}
		return err
	})
	if err != nil {
		return err
	}

	applied, err := s.applied(ctx)
	if err != nil {
		return err
	}
	if err := checkKnown(applied); err != nil {
		return err
	}

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		err := s.waitOutContention(ctx, fmt.Sprintf("apply migration %d", m.version), func() error {
			err := s.apply(ctx, m)
			if err != nil {
				// Another instance may have applied it first; its version row is then recorded.
				if again, readErr := s.applied(ctx); readErr == nil && again[m.version] {
					return nil
				}
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

const (
	contentionMinDelay = 10 * time.Millisecond
	contentionMaxDelay = 250 * time.Millisecond
)

// waitOutContention runs step until it succeeds. A failure that the dialect classifies as contention with
// another instance is waited out with a short, growing delay, until the context ends. Any other failure is
// returned at once.
func (s *Store) waitOutContention(ctx context.Context, name string, step func() error) error {
	delay := contentionMinDelay
	for {
		err := step()
		if err == nil {
			return nil
		}
		if !s.dialect.isContention(err) {
			return fmt.Errorf("sqlstore: %s: %w", name, err)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("sqlstore: %s: waiting for another instance: %w (last error: %v)", name, ctx.Err(), err)
		case <-timer.C:
		}
		delay = min(delay*2, contentionMaxDelay)
	}
}

// apply runs one migration and records its version in a single transaction.
func (s *Store) apply(ctx context.Context, m migration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range m.statements(s.dialect, s.prefix) {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	insert := fmt.Sprintf("INSERT INTO %s (version, applied_at) VALUES (%s, %s)", s.migrationsTable(), s.dialect.placeholder(1), s.dialect.placeholder(2))
	if _, err := tx.ExecContext(ctx, insert, m.version, s.dialect.encodeTime(time.Now())); err != nil {
		return err
	}
	return tx.Commit()
}

// checkSchema verifies, without changing anything, that every known migration is applied and none unknown.
func (s *Store) checkSchema(ctx context.Context) error {
	applied, err := s.applied(ctx)
	if err != nil {
		return fmt.Errorf("sqlstore: schema is not current (migrations are disabled): %w", err)
	}
	if err := checkKnown(applied); err != nil {
		return err
	}
	var missing []int
	for _, m := range migrations {
		if !applied[m.version] {
			missing = append(missing, m.version)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("sqlstore: schema is not current (migrations are disabled): migrations %v are missing", missing)
	}
	return nil
}

func (s *Store) applied(ctx context.Context) (map[int]bool, error) {
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf("SELECT version FROM %s", s.migrationsTable()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := map[int]bool{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		applied[v] = true
	}
	return applied, rows.Err()
}

// checkKnown refuses a database that was migrated by a newer version of the library.
func checkKnown(applied map[int]bool) error {
	known := map[int]bool{}
	for _, m := range migrations {
		known[m.version] = true
	}
	var unknown []int
	for v := range applied {
		if !known[v] {
			unknown = append(unknown, v)
		}
	}
	if len(unknown) > 0 {
		sort.Ints(unknown)
		return fmt.Errorf("sqlstore: the database schema has migrations %v that this version does not know (latest known: %d); it was migrated by a newer version", unknown, latestVersion())
	}
	return nil
}
