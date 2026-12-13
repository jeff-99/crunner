# Proposal

## Why

A task can't carry identifying labels such as a tenant or customer ID, and it can't report what it did, such as the ID of an export it created in another system. The state store therefore can't persist, route or log by tenant, and the run log can't link an invocation to the external work it created. `TriggerMetadata`, the value a task receives today, is a plain struct of fields with nowhere to add anything, and it mixes "this invocation" with "the task's history".

## What Changes

- Add `WithTags(map[string]string)`: labels fixed per registration, such as `tenant_id`. A replacement brings its own tags.
- **BREAKING (API)**: replace `TriggerMetadata` with `*Invocation`. The task signature becomes `Task func(ctx context.Context, inv *Invocation) error`. An `Invocation` exposes read-only methods `TaskID()`, `Window()`, `ExpectedAt()`, `StartedAt()`, `Tag(key)`, `Tags()` and `Stats()`, and the write method `Annotate(key, value)`. New value types `Window` (start, end) and `Stats` (counts, last run times, last error) group what `TriggerMetadata` held.
- Annotations are scoped to one invocation, safe for concurrent use, and kept when the invocation fails or panics. The invocation is sealed when the task function returns: later `Annotate` calls are ignored and logged at debug level.
- **BREAKING (API)**: callbacks receive a read-only `InvocationInfo` interface, which `*Invocation` implements without `Annotate`: `SuccessCallback func(ctx, InvocationInfo)`, `ErrorCallback func(ctx, InvocationInfo, error)`, `SkipCallback func(ctx, InvocationInfo)` and `SuspendCallback func(ctx, InvocationInfo, error)` (which drops its separate task ID parameter). `RemovedCallback` is unchanged.
- The state store sees both: `TaskState` gains `Tags`, and the run record becomes `InvocationRecord` with `Tags` and `Annotations`. `RunOutcome` becomes `Outcome`. `Load` and `Delete` stay keyed by task ID.
- **BREAKING (API)**: `TaskInfo` gains `Tags`, and its `WindowStart` and `WindowEnd` become `Window`.
- `SimpleTask` stays for tasks that need none of this. There is no compatibility layer for the old signatures.

## Capabilities

### New Capabilities
- `task-metadata`: task tags, the invocation passed to a task, annotations and sealing, and the read-only view passed to callbacks.

### Modified Capabilities
- `task-execution`: "Trigger metadata" is replaced by the invocation a task receives.
- `state-persistence`: saved task state includes tags, and the run record becomes an invocation record with tags and annotations.

## Impact

- Code: `task.go` (`Task`, `SimpleTask`), a new `invocation.go` (`Invocation`, `InvocationInfo`, `Window`, `Stats`), `scheduler.go` (options, callbacks, building and sealing invocations, `TaskInfo`), `store.go` (renamed record and outcome types, tags and annotations), and every test, example and caller using `TriggerMetadata` or the callback signatures.
- API: **BREAKING**: `Task`, all callbacks except `RemovedCallback`, `TriggerMetadata` removed, `TaskInfo` window fields, and the state store's record and outcome types. Additive: `WithTags`, `Invocation`, `InvocationInfo`, `Window`, `Stats`.
- Dependencies: none added. **Depends on `add-state-store` and `add-failure-suspension`** (archive them first): it renames the store's record types and changes `SuspendCallback`. Earlier changes keep using `TriggerMetadata` until this one lands.
- `add-opentelemetry` (a separate proposal) may want to use tags and annotations as span attributes; it should be rebased onto the `Invocation` API if it lands after this change.
