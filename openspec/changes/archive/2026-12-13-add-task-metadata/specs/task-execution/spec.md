# Spec Delta

## REMOVED Requirements

### Requirement: Trigger metadata
**Reason**: Replaced by the invocation each task receives, which also carries the task ID, tags and annotations (see the `task-metadata` capability, requirement "Invocation").
**Migration**: Change task functions from `func(ctx context.Context, meta TriggerMetadata) error` to `func(ctx context.Context, inv *Invocation) error`, and read the window, times and statistics through `inv.Window()`, `inv.ExpectedAt()`, `inv.StartedAt()` and `inv.Stats()`.
