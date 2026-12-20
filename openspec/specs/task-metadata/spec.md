# task-metadata Specification

## Purpose
Lets callers label tasks with tags, lets a task annotate each invocation with what it did, and gives tasks and callbacks one consistent view of an invocation.

## Requirements

### Requirement: Task tags
A task SHALL accept a set of string tags at registration, empty by default. The scheduler SHALL copy the tags at registration, so later changes to the caller's map have no effect. A replacement SHALL use its own tags. The tags SHALL be visible in every invocation of the task, in the task's snapshot and to the state store.

#### Scenario: Tags visible to the task and in snapshots
- **WHEN** a task is registered with tags `tenant_id=t1` and runs
- **THEN** the invocation reports tag `tenant_id` with value `t1`, and the task's snapshot lists the same tags

#### Scenario: Caller's map is copied
- **WHEN** the caller changes its tag map after registering the task
- **THEN** the task's tags are unchanged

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

### Requirement: Sealed invocation
An invocation SHALL be sealed as soon as the task function returns or panics, before any callback is invoked. Annotations made after an invocation is sealed SHALL be ignored and SHALL NOT appear in any record. An invocation of a run skipped for drift SHALL be sealed from the start.

#### Scenario: Annotation from a lingering goroutine
- **WHEN** a task starts a goroutine that annotates its invocation after the task has returned
- **THEN** that annotation does not appear in the invocation record

#### Scenario: Callback cannot annotate
- **WHEN** a success callback converts its invocation view back to the invocation and annotates it
- **THEN** that annotation does not appear in the invocation record

### Requirement: Callbacks receive the invocation
The success, error, skip and suspend callbacks SHALL receive a read-only view of the invocation they concern, offering the same read methods as the invocation and no way to annotate. The error and suspend callbacks SHALL also receive the error. A skipped invocation's start time SHALL be the time the skip was decided. The removed callback SHALL receive no invocation.

#### Scenario: Error callback sees the window
- **WHEN** a task's invocation for window [10s, 20s) fails with error "boom"
- **THEN** the error callback receives a view reporting window [10s, 20s) and the task's tags, and the error "boom"

#### Scenario: Skip callback sees the skipped window
- **WHEN** an invocation for window [10s, 20s) is skipped for drift at 27s
- **THEN** the skip callback receives a view reporting window [10s, 20s), expected time 20s and start time 27s

#### Scenario: Suspend callback identifies the task
- **WHEN** a task with ID "export" is suspended
- **THEN** the suspend callback receives a view reporting task ID "export", the window of the invocation that failed last, and its error

### Requirement: Invocations report manual runs
An invocation SHALL report whether it was started by running the task now rather than by its schedule, to the task and to its callbacks.

#### Scenario: Scheduled run
- **WHEN** a task runs on its schedule
- **THEN** its invocation reports that it is not manual

#### Scenario: Manual run
- **WHEN** a task is run now
- **THEN** its invocation, and the invocation passed to its success and error callbacks, report that it is manual
