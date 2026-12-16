## MODIFIED Requirements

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
