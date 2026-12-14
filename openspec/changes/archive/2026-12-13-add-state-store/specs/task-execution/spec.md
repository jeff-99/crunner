# Spec Delta

## MODIFIED Requirements

### Requirement: Trigger windows
The windows of a task SHALL be contiguous and non-overlapping: each window SHALL start exactly at the end of the task's previous successful window, and its end SHALL be a point of the schedule's sequence computed from the previous window's end, independent of when runs actually started or finished. The first window SHALL start at the task's restored covered-until point when the state store holds state for it; otherwise when the task is first scheduled — at registration on a running scheduler, at Start for a task registered while the scheduler was idle — or at NotBefore when backfilling. A window normally spans one step of the schedule; after a run is skipped for drift or a caught-up task's run fails, the next window spans several steps (see Drift skipping and Failed runs leave their window open). Window starts and ends SHALL always be points of the schedule's sequence, except a restored covered-until point, which is whatever the previous run saved.

#### Scenario: First window
- **WHEN** a task without backfill is registered on a running scheduler and runs for the first time
- **THEN** its window starts at the registration time and ends at the schedule's next run time

#### Scenario: First window of a task registered before Start
- **WHEN** an interval task of 10 seconds is registered on an idle scheduler and the scheduler is started 1 minute later
- **THEN** its first window starts at the Start time and ends 10 seconds later, and the run is not skipped

#### Scenario: Late start does not shift windows
- **WHEN** an interval task of 10 seconds with window [T, T+10s) starts its run 2 seconds late
- **THEN** its next window is [T+10s, T+20s), not [T+10s, T+22s)

#### Scenario: Windows stay on the grid over time
- **WHEN** an interval task of 10 seconds runs 100 times, each run starting with a small delay
- **THEN** the 100th window ends exactly 1000 seconds after the first window's start
