# sql-state-store Specification

## Purpose
Persists task state and the invocation log in a relational database (PostgreSQL, SQL Server or SQLite) through a host-supplied `database/sql` connection, so tasks resume after a process restart.

## Requirements

### Requirement: Store on a host-supplied database
The library SHALL provide a state store that works on a `*sql.DB` opened by the host and a dialect chosen from PostgreSQL, SQL Server and SQLite. The store SHALL implement the scheduler's state store contract and SHALL be safe for concurrent use.

#### Scenario: Resume after a restart
- **GIVEN** a scheduler using a SQL store whose task "import" succeeded for windows up to T
- **WHEN** the process exits and a new scheduler with a SQL store on the same database registers "import" and starts
- **THEN** the task's first window starts at T and its snapshot shows the saved counts

#### Scenario: Each dialect
- **WHEN** the store is used with PostgreSQL, SQL Server and SQLite
- **THEN** saving, loading and deleting state and recording invocations behave identically on all three

### Requirement: Schema migrations run on construction
Creating a store SHALL apply, in order, every schema migration the database has not yet had, and SHALL record each applied migration's version in a migrations table, so that a fresh database receives the complete schema and an existing database receives only what it lacks. Existing data SHALL be preserved.

#### Scenario: Fresh database
- **WHEN** a store is created on an empty database
- **THEN** its state table, invocation table, index and migrations table exist afterwards, and the migrations table lists every migration

#### Scenario: Existing schema is kept
- **WHEN** a store is created on a database that already holds its current schema with saved state
- **THEN** no migration is applied again, construction succeeds and the saved state can be loaded

#### Scenario: Pending migration is applied
- **WHEN** a store is created on a database whose migrations table lacks the latest migration
- **THEN** that migration is applied and recorded, and the data already in the tables is kept

### Requirement: Failing and concurrent migrations
When a migration fails, construction SHALL return an error and no store, and the failed migration SHALL leave no partial changes. When the database records a migration version that this version of the library does not know, construction SHALL return an error and change nothing. Several stores starting at the same time on the same database SHALL all succeed. A construction that loses a race for the migrations table or for a migration SHALL wait for the other instance to finish, until its context ends, and a failure that is not contention SHALL be returned at once.

#### Scenario: Schema from a newer version
- **WHEN** a store is created on a database whose migrations table holds a version this library does not know
- **THEN** construction returns an error and changes nothing

#### Scenario: No DDL rights
- **WHEN** a store is created on a database where its tables do not exist and the connection may not create tables
- **THEN** construction returns an error at once, without waiting

#### Scenario: Concurrent startup
- **WHEN** several stores are created at the same time on an empty database
- **THEN** every construction succeeds and the schema is created once

#### Scenario: Concurrent startup is reliable
- **WHEN** five stores are created at the same time on an empty SQLite database, repeated 100 times with a fresh database each time
- **THEN** every construction in every repetition succeeds

#### Scenario: Contention outlasting the context
- **WHEN** a store is created while another connection holds the database locked and the context ends before it is released
- **THEN** construction returns an error wrapping the context's error and naming the step it was waiting for

### Requirement: Migrations can be skipped
A store SHALL be creatable without running migrations. In that case construction SHALL only check that the database's schema is current, and SHALL return an error, without changing anything, when a migration is missing.

#### Scenario: Current schema
- **WHEN** a store is created without migrations on a database that holds the current schema
- **THEN** construction succeeds

#### Scenario: Outdated schema
- **WHEN** a store is created without migrations on an empty database
- **THEN** construction returns an error and no table is created

### Requirement: Constructors per dialect
The library SHALL provide a constructor for each dialect that takes the database connection and options and behaves exactly like the general constructor with that dialect.

#### Scenario: Shortcut
- **WHEN** a store is created with the SQLite constructor on a database
- **THEN** it behaves the same as one created with the general constructor and the SQLite dialect

### Requirement: Saved state round trip
Loading a task's state SHALL return exactly what was last saved for that task ID: its covered-until point, tags, counts, last run, last successful and last errored run times, and last error text. Times SHALL be returned as the same instants, in UTC, at least to microsecond precision. Zero times SHALL be returned as zero times, and a task without saved state SHALL be reported as not found.

#### Scenario: Round trip
- **WHEN** state with covered-until 2026-01-01T10:00:00.123456Z, tag `tenant_id=t1`, count 3, error count 1, last errored run time and last error "boom" is saved and loaded
- **THEN** the loaded state equals the saved state

#### Scenario: Zero times
- **WHEN** state without a last successful run time is saved and loaded
- **THEN** the loaded last successful run time is the zero time

#### Scenario: Unknown task
- **WHEN** the state of a task ID that was never saved is loaded
- **THEN** it is reported as not found without an error

### Requirement: Recording is atomic
Recording SHALL save the task's state and append its invocation record in one transaction: either both are written or neither is, and a failure SHALL be returned as an error.

#### Scenario: Failed record leaves nothing half-written
- **WHEN** recording fails after the state was written but before the invocation was inserted
- **THEN** neither the new state nor the invocation is in the database and the error is returned

### Requirement: Invocation log
By default, every recorded invocation record SHALL be stored as one row with its task ID, tags, invocation ID, attempt number, window start and end, expected trigger time, outcome, error text, annotations, start, finish and skip times, and the time it was recorded. The store SHALL NOT delete invocations on its own. An option SHALL turn the invocation log off, in which case only state is saved. Rows stored before the invocation ID and attempt number were recorded SHALL be kept, with no invocation ID and attempt number 1.

#### Scenario: Invocation stored
- **WHEN** a task with tag `tenant_id=t1` fails an invocation for window [10s, 20s) after annotating `export_id=x-1`
- **THEN** the invocation table holds a row for that task with outcome failed, the error text, window [10s, 20s), attempt 1, its invocation ID, tag `tenant_id=t1` and annotation `export_id=x-1`

#### Scenario: Attempts grouped by invocation
- **WHEN** a task fails two attempts of one invocation and succeeds on the third
- **THEN** the invocation table holds three rows with the same invocation ID and attempts 1, 2 and 3

#### Scenario: Log turned off
- **WHEN** a store is created with the invocation log turned off and a task runs
- **THEN** its state is saved and the invocation table receives no rows

#### Scenario: Existing rows after upgrade
- **WHEN** a store is created on a database whose invocation table holds rows from before the invocation ID and attempt were recorded
- **THEN** the migration is applied, those rows are kept, and they have no invocation ID and attempt 1

### Requirement: Delete keeps history
Deleting a task's state SHALL remove its saved state and SHALL keep its invocation history.

#### Scenario: Delete
- **WHEN** a task with saved state and three recorded invocations is deleted
- **THEN** its state is no longer found and its three invocations remain

### Requirement: Table prefix
Table names, including the migrations table, SHALL start with a prefix, `crunner_` by default, that the host can change. A prefix containing anything other than letters, digits and underscores SHALL be rejected at construction.

#### Scenario: Custom prefix
- **WHEN** a store is created with prefix `jobs_`
- **THEN** its tables are named `jobs_task_state`, `jobs_invocations` and `jobs_schema_migrations`

#### Scenario: Unsafe prefix
- **WHEN** a store is created with prefix `x; DROP TABLE y`
- **THEN** construction returns an error and no statement is executed

### Requirement: Context is respected
Every database call SHALL use the context it was given, so a cancelled or expired context ends the call with an error.

#### Scenario: Cancelled context
- **WHEN** state is loaded with a context that is already cancelled
- **THEN** the load returns an error

### Requirement: Manual flag in the invocation log
The invocation log SHALL store whether each record belongs to a manual invocation. A migration SHALL add the flag to existing databases, rows stored before it SHALL be kept and read as not manual, and the store SHALL return the flag unchanged.

#### Scenario: Manual record stored
- **WHEN** a manual invocation's record is saved
- **THEN** its row in the invocation log is marked manual

#### Scenario: Old rows
- **WHEN** a database with invocation rows from before the flag is migrated
- **THEN** the rows are kept and are not marked manual
