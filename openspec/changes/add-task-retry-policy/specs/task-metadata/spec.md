## MODIFIED Requirements

### Requirement: Invocation
An invocation SHALL be the work for one window and SHALL consist of one or more attempts (see task-retries). Each attempt of a task SHALL receive a context and an invocation value that reports, read-only: the task ID; the invocation ID, shared by all attempts of the invocation; the attempt number, starting at 1; the trigger window; the expected trigger time (the window end); the time the attempt started; the task's tags; and the task's statistics before this invocation (run, success and error counts, last run, last successful and last errored run times, and the last error). The statistics SHALL be the same for every attempt of an invocation. Each attempt SHALL receive a separate value: nothing written to one attempt's value SHALL be visible in another.

#### Scenario: Task receives its window and identity
- **WHEN** a task registered with ID "export" runs for window [10s, 20s) and starts at 20s
- **THEN** its invocation reports task ID "export", a non-empty invocation ID, attempt 1, window [10s, 20s), expected time 20s and start time 20s

#### Scenario: Statistics before this invocation
- **WHEN** a task that has run twice, once successfully, is invoked a third time
- **THEN** its invocation reports count 2, success count 1 and error count 1

#### Scenario: Statistics frozen across attempts
- **WHEN** a task that has run twice successfully fails its first attempt of a third invocation and is retried
- **THEN** the second attempt reports count 2, success count 2 and error count 0

#### Scenario: Retry reports its attempt
- **WHEN** a task's first attempt for window [10s, 20s) fails and is retried at 22s
- **THEN** the second attempt reports the same invocation ID and window as the first, attempt 2, expected time 20s and start time 22s

#### Scenario: Tags cannot be changed through the invocation
- **WHEN** a task modifies the tag map returned by its invocation
- **THEN** the task's tags are unchanged for later invocations and in its snapshot

### Requirement: Annotations
A task SHALL be able to annotate its attempt with string key-value pairs, including from goroutines it starts. A later annotation with the same key SHALL replace the earlier value. Annotations SHALL belong to that attempt only, SHALL NOT be carried over to a retry, and SHALL be kept when the attempt fails or panics.

#### Scenario: Annotation recorded
- **WHEN** a task annotates its invocation with `export_id=x-123` and succeeds
- **THEN** the invocation record passed to the state store contains annotation `export_id=x-123`

#### Scenario: Annotations kept on failure
- **WHEN** a task annotates `export_id=x-123` and then returns an error
- **THEN** the invocation record contains annotation `export_id=x-123`

#### Scenario: Annotations kept on panic
- **WHEN** a task annotates `export_id=x-123` and then panics
- **THEN** the invocation record contains annotation `export_id=x-123`

#### Scenario: Next invocation starts empty
- **WHEN** a task annotates one invocation and runs again
- **THEN** the next invocation record contains only annotations made during that next invocation

#### Scenario: Retry starts empty
- **WHEN** a task annotates `export_id=x-123` in its first attempt, fails, and annotates nothing in its retry
- **THEN** the record of the first attempt contains `export_id=x-123` and the record of the retry contains no annotations

#### Scenario: Concurrent annotations
- **WHEN** a task annotates its invocation with different keys from 10 goroutines and waits for them before returning
- **THEN** the invocation record contains all 10 annotations and the race detector reports no data race
