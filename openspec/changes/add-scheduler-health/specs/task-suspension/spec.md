## MODIFIED Requirements

### Requirement: Suspended tasks in snapshots
A task snapshot SHALL report the status suspended for a suspended task. A suspended task SHALL report no next run time.

#### Scenario: Snapshot of a suspended task
- **WHEN** a suspended task is inspected
- **THEN** its snapshot reports the status suspended, no next run time, and its counts and last error
