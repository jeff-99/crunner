## ADDED Requirements

### Requirement: Manual flag in the invocation log
The invocation log SHALL store whether each record belongs to a manual invocation. A migration SHALL add the flag to existing databases, rows stored before it SHALL be kept and read as not manual, and the store SHALL return the flag unchanged.

#### Scenario: Manual record stored
- **WHEN** a manual invocation's record is saved
- **THEN** its row in the invocation log is marked manual

#### Scenario: Old rows
- **WHEN** a database with invocation rows from before the flag is migrated
- **THEN** the rows are kept and are not marked manual
