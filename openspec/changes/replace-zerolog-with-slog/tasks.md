## 1. Logger option and level

- [ ] 1.1 Add exported `LevelTrace = slog.Level(-8)`, change `WithLogger` to accept `*slog.Logger` (nil → discard, checked explicitly) and default the field to `slog.New(slog.DiscardHandler)` in `New`; verify `go build ./...` succeeds
- [ ] 1.2 Add a private trace helper guarded by `Logger.Enabled`; verify with a unit test that a handler at debug level receives no trace records

## 2. Migrate log calls

- [ ] 2.1 Rewrite every zerolog call in `scheduler.go` and `invocation.go` (including the `Invocation` logger field and the `Msgf` call) to slog with the same message, level and attribute keys; verify `grep -n zerolog *.go` returns nothing
- [ ] 2.2 Port `telemetry_test.go` (including the OTel parity test, comparing recorded slog records) and `onetime_test.go` to slog, and fix the zerolog mention in the `telemetry.go` doc comment; verify `go test -race ./...` passes
- [ ] 2.3 Add tests (using `testing/synctest` to drive time) with a recording handler: default/nil logger emits nothing, a custom logger receives records with a `task` attribute, trace records appear only when the handler level is `LevelTrace`; verify they pass

## 3. Dependencies and docs

- [ ] 3.1 Run `go mod tidy` and verify `github.com/rs/zerolog` no longer appears in `go.mod` or `go.sum`
- [ ] 3.2 Update README/package docs to show `WithLogger(slog.New(...))` and `LevelTrace` usage, and note the breaking change, the duration unit difference, and that zerolog users can bridge with an existing slog-to-zerolog handler (no adapter is shipped); verify the documented snippet compiles (e.g. as an `Example` test)
