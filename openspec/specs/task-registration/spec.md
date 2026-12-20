# task-registration Specification

## Purpose

Defines how tasks are registered with, replaced in, removed from and listed by a scheduler.

## Requirements

### Requirement: Registering a task
The scheduler SHALL accept a task function, a schedule and per-task options, and store the task under its ID. Registration is allowed whether or not the scheduler is running.

#### Scenario: Register while running
- **WHEN** a task is registered on a running scheduler
- **THEN** the task is scheduled immediately according to its schedule

#### Scenario: Register while idle
- **WHEN** a task is registered on an idle scheduler
- **THEN** the task is stored and scheduled when the scheduler starts

#### Scenario: Valid registration returns no error
- **WHEN** a non-nil task is registered with a non-nil schedule and valid options
- **THEN** RegisterTask returns nil

### Requirement: Task identity
Each task SHALL have an ID that is fixed at registration and does not change for the lifetime of the registration. When no ID is given, or the given ID is empty, the scheduler SHALL generate exactly one random ID prefixed with `task-` at registration and use it for every subsequent lookup, scheduling, replacement and removal of that task.

#### Scenario: Explicit ID
- **WHEN** a task is registered with an ID option
- **THEN** the task is stored under that ID

#### Scenario: Generated ID
- **WHEN** a task is registered without an ID option
- **THEN** the task is stored under a generated `task-` ID

#### Scenario: Empty ID
- **WHEN** a task is registered with an empty ID option on a running scheduler
- **THEN** the task is stored under a generated `task-` ID and runs on its schedule

#### Scenario: Generated ID is stable
- **WHEN** a task with a generated ID has been registered
- **THEN** the same ID is used for every run of the task and removing the task by that ID succeeds

#### Scenario: Generated IDs are distinct
- **WHEN** two tasks are registered without an ID option
- **THEN** each is stored under a different generated ID and both run

### Requirement: Replacing a task
Registering a task with an ID that is already registered SHALL replace the existing task: its pending timer is stopped, its removed callback is invoked asynchronously, and only the new task is scheduled from then on. Replacement SHALL be atomic: when registrations with the same ID race, exactly one task ends up registered and every other task registered under that ID is displaced and has its removed callback invoked exactly once. Replacement and removal are the only events that invoke a task's removed callback. Replacement SHALL keep the task's saved state in the state store and the new task SHALL continue from it.

#### Scenario: Overwrite with same ID
- **WHEN** a second task is registered under an existing ID
- **THEN** the first task no longer runs, its removed callback is called, and the second task runs on its schedule

#### Scenario: Concurrent registrations with the same ID
- **WHEN** N tasks are registered under the same ID concurrently
- **THEN** exactly one of them remains registered and runs, and the removed callbacks of the other N-1 are each called exactly once

#### Scenario: Overwrite keeps saved state
- **WHEN** a task with saved state is replaced by a registration with the same ID
- **THEN** the saved state is not deleted and the new task continues from it

#### Scenario: Overwrite does not call the skip callback
- **WHEN** a task with a skip callback is replaced
- **THEN** its skip callback is not called

### Requirement: Removing a task
The scheduler SHALL remove a task by ID, using a caller-supplied context: it stops the task's pending timer, invokes its removed callback asynchronously and deletes the task's saved state from the state store. Removal SHALL be atomic: when removals of the same ID race, exactly one succeeds.

#### Scenario: Remove existing task
- **WHEN** a registered task is removed
- **THEN** it no longer runs and its removed callback is called

#### Scenario: Remove unknown task
- **WHEN** RemoveTask is called with an ID that is not registered
- **THEN** an error matching `ErrTaskNotFound` is returned

#### Scenario: Concurrent removals of the same ID
- **WHEN** RemoveTask is called concurrently several times for one registered ID
- **THEN** exactly one call returns no error, the others return an error matching `ErrTaskNotFound`, and the removed callback is called exactly once

#### Scenario: Removal does not call the skip callback
- **WHEN** a task with a skip callback is removed
- **THEN** its skip callback is not called

#### Scenario: Removal deletes saved state
- **WHEN** a task with saved state is removed
- **THEN** its saved state is deleted from the state store

### Requirement: Listing tasks
The scheduler SHALL return a snapshot of every registered task, ordered by task ID.

#### Scenario: List registered tasks
- **WHEN** two tasks are registered and ScheduledTasks is called
- **THEN** two task snapshots are returned, carrying the IDs of the two tasks in ascending order

### Requirement: Registration validation
RegisterTask SHALL reject, with a non-nil error and without storing or scheduling anything, a nil task, a nil schedule, an interval schedule with a non-positive interval, a cron schedule that was not built by the cron constructor, a negative MaxDrift, a NotAfter that is not after NotBefore, backfill without NotBefore, a maximum number of runs of zero or less, a nil callback function, and an invalid retry policy. A retry policy SHALL be invalid when its maximum number of retries is less than 1, its initial delay is not greater than 0, its multiplier is negative or greater than 0 and less than 1, its maximum delay is negative, or its initial delay is not less than the task's MaxDrift. A problem with a single scheduling option SHALL be detected by that option when RegisterTask applies it. The error SHALL match an exported sentinel error via errors.Is, and all detected problems, from options and from checks that combine options or concern the schedule, SHALL be reported together. A rejected registration SHALL leave an existing task with the same ID untouched.

#### Scenario: Nil task
- **WHEN** RegisterTask is called with a nil task
- **THEN** an error matching ErrInvalidTask is returned and no task is stored

#### Scenario: Nil schedule
- **WHEN** RegisterTask is called with a nil schedule
- **THEN** an error matching ErrInvalidSchedule is returned and no task is stored

#### Scenario: Zero interval
- **WHEN** RegisterTask is called with an interval schedule of 0
- **THEN** an error matching ErrInvalidSchedule is returned

#### Scenario: Zero cron schedule
- **WHEN** RegisterTask is called with a zero-value cron schedule, such as a struct literal with only the expression set
- **THEN** an error matching ErrInvalidSchedule is returned and no task is stored

#### Scenario: Negative drift
- **WHEN** RegisterTask is called with a negative MaxDrift
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Inverted time range
- **WHEN** RegisterTask is called with NotAfter equal to or before NotBefore
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Non-positive max runs
- **WHEN** RegisterTask is called with a maximum of 0 runs
- **THEN** an error matching ErrInvalidOption is returned and no task is stored

#### Scenario: Backfill without start
- **WHEN** RegisterTask is called with backfill enabled and no NotBefore
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Nil callback
- **WHEN** RegisterTask is called with a success, error, skip, removed or completed callback option holding a nil function
- **THEN** an error matching ErrInvalidOption is returned

#### Scenario: Omitted callback
- **WHEN** RegisterTask is called without any callback option
- **THEN** registration succeeds

#### Scenario: Retry delay does not fit MaxDrift
- **WHEN** RegisterTask is called with MaxDrift 30 seconds and a retry policy with initial delay 30 seconds
- **THEN** an error matching ErrInvalidOption is returned and no task is stored

#### Scenario: Retry delay fits MaxDrift
- **WHEN** RegisterTask is called with MaxDrift 30 seconds and a retry policy with 3 retries and initial delay 29 seconds
- **THEN** registration succeeds

#### Scenario: Invalid retry policy fields
- **WHEN** RegisterTask is called with a retry policy with 0 retries, with an initial delay of 0, with a multiplier of 0.5, or with a negative maximum delay
- **THEN** each registration returns an error matching ErrInvalidOption

#### Scenario: Multiple problems
- **WHEN** RegisterTask is called with a nil task and a negative MaxDrift
- **THEN** the returned error matches both ErrInvalidTask and ErrInvalidOption

#### Scenario: Several invalid options
- **WHEN** RegisterTask is called with a nil success callback and a maximum of 0 runs
- **THEN** the returned error matches ErrInvalidOption and describes both problems

#### Scenario: Rejected re-registration keeps the running task
- **WHEN** a task is registered again under the same ID with a maximum of 0 runs
- **THEN** RegisterTask returns an error and the existing task keeps running

### Requirement: Rejected registration leaves existing task intact
A registration that fails validation SHALL NOT replace, remove or reschedule a task already registered under the same ID.

#### Scenario: Invalid overwrite
- **WHEN** a task is registered under ID "a" and then an invalid registration is attempted under ID "a"
- **THEN** the original task keeps running on its schedule and its removed callback is not called

### Requirement: Task priority
A task SHALL have an integer priority set at registration, defaulting to 0, where a higher value means more important. Any integer, including negative values, SHALL be accepted. The priority SHALL only affect the order in which queued runs start (see run-admission), and SHALL have no effect while the scheduler has no concurrent-run limit or has free slots.

#### Scenario: Default priority
- **WHEN** a task is registered without a priority option
- **THEN** its priority is 0

#### Scenario: Negative priority
- **WHEN** a task is registered with priority -5
- **THEN** registration succeeds and the task's queued runs rank below those of priority 0 tasks

#### Scenario: Replacement takes the new priority
- **WHEN** a task registered with priority 1 is replaced by a registration with the same ID and priority 7
- **THEN** the task's priority is 7

### Requirement: Nil options are rejected
RegisterTask SHALL reject a nil scheduling option with an error matching ErrInvalidOption instead of panicking, and SHALL report it together with any other detected problem.

#### Scenario: Nil option
- **WHEN** RegisterTask is called with a nil option among valid ones
- **THEN** an error matching ErrInvalidOption is returned and no task is stored

#### Scenario: Nil option with another problem
- **WHEN** RegisterTask is called with a nil option and a nil task
- **THEN** the returned error matches both ErrInvalidOption and ErrInvalidTask
