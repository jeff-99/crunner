## MODIFIED Requirements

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
