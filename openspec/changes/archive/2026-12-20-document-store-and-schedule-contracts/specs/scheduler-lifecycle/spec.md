## ADDED Requirements

### Requirement: Nil scheduler options are ignored
The constructor SHALL ignore a nil option and apply the others.

#### Scenario: Nil scheduler option
- **WHEN** a scheduler is created with a nil option among valid ones
- **THEN** no panic occurs and the valid options are applied
