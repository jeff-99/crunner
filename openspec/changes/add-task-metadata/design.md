# Design

## Context

A task is `func(ctx context.Context, meta TriggerMetadata) error`. The main loop builds a `TriggerMetadata` copy per run (`metaCopy`) and the run goroutine passes it to the task. The success and error callbacks run in that goroutine after the task returns and before the result is sent on `doneCh`. The skip callback gets a `TriggerMetadata` copy, and after `add-failure-suspension` the suspend callback gets one too. After `add-state-store`, `handleRunResult` and the skip path call `StateStore.Record` with a `TaskState` and a `RunRecord`. See proposal.md for the motivation and `specs/task-metadata/spec.md` for the behaviour.

## Goals / Non-Goals

**Goals:**
- One type describes an invocation for tasks and callbacks. The only difference is that tasks can annotate.
- Annotations reach the store without locks on the main loop.

**Non-Goals:**
- Annotations that persist across invocations, annotations in `TaskInfo`, or values other than strings.
- Validation or limits on tag and annotation keys and values.
- Routing `Load` and `Delete` by tags (both stay keyed by task ID; a store that routes on load can encode the tenant in the ID).

## Decisions

### Types

```go
type Window struct{ Start, End time.Time }

type Stats struct {
    Count, Succeeded, Failed          int
    LastRun, LastSuccess, LastFailure time.Time
    LastError                         error
}

type InvocationInfo interface {
    TaskID() string
    Window() Window
    ExpectedAt() time.Time
    StartedAt() time.Time
    Tag(key string) (string, bool)
    Tags() map[string]string // a copy
    Stats() Stats
}

type Invocation struct {
    taskID   string
    window   Window
    expected time.Time
    started  time.Time
    tags     map[string]string
    stats    Stats

    mu          sync.Mutex
    sealed      bool
    annotations map[string]string
}

func (i *Invocation) Annotate(key, value string)

type Task func(ctx context.Context, inv *Invocation) error
```

Methods instead of exported fields make the invocation read-only for everything except annotations. `Stats` uses zero times for "never", like `TaskInfo` already does, instead of `TriggerMetadata`'s pointers.

`Window` also replaces the separate window fields in `TaskInfo` and in the store's record (`InvocationRecord.Window`).

*Alternative:* embed `TriggerMetadata` in the new type. Rejected: it keeps the mix of "this invocation" and "history", and exported fields would be writable by the task.

### The unit keeps its state; the invocation is built from it
The unit's internal fields (window, counts, times, last error) stay as they are in the main loop. `startRun` builds an `*Invocation` from them in place of `metaCopy`, with a copy of the unit's tags. The skip path and the suspension path build an invocation that is sealed at once. Nothing in the main loop reads an invocation back except the sealed annotations.

### Sealing
`Annotate` takes the mutex, returns if `sealed`, and otherwise writes to a lazily created map. A dropped annotation is logged at debug level with the task ID and key. The scheduler calls an unexported `seal()` in the run goroutine directly after the task function returns, after the existing `recover`, so a panic also reaches it. `seal()` sets `sealed`, takes the map and clears the field, so the map passes to `runResult` and then to the main loop without copying. The callbacks run after `seal()`, which makes `InvocationInfo` effectively read-only even for a callback that type-asserts back to `*Invocation`.

*Alternative:* a wrapper struct that hides `Annotate` from callbacks. Rejected: sealing already guarantees it, and the interface is the clear signal to callers.

### Tags
`WithTags` copies the map into `SchedulingOptions.Tags`. `Tags()` on an invocation returns a copy, and `Tag(key)` reads without copying. `TaskInfo.Tags` is filled by `publish` from the unit's copy. The unit's map is never changed after registration, so reading it needs no lock.

### Store types
`RunRecord` becomes `InvocationRecord` with `Tags`, `Annotations` and `Window`. `RunOutcome` becomes `Outcome` (`Succeeded`, `Failed`, `Skipped`). `TaskState` gains `Tags`. The memory store saves `TaskState` and still ignores the record, so it keeps tags and drops annotations.

## Risks / Trade-offs

- [Every task, callback, test and example must change signature] → BREAKING by design, stated in the proposal. Mostly mechanical. `SimpleTask` covers tasks that need nothing.
- [Annotations made by goroutines that outlive the task are silently lost] → Specified, and logged at debug level. Tasks should wait for their goroutines before returning.
- [Tags and annotations have no size limit] → A task that writes huge values makes its own records huge. Accepted, in line with sensible defaults over guards.

## Migration Plan

No compatibility layer. Change task functions to `func(ctx context.Context, inv *crunner.Invocation) error`, callbacks to the new signatures, `TaskInfo.WindowStart`/`WindowEnd` to `TaskInfo.Window`, and store implementations to `InvocationRecord` and `Outcome`.
