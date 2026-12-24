# Release checklist

What was needed before the first public release, and what is left. Behaviour and API work is tracked as
OpenSpec changes in `openspec/`.

## Done

- [x] Rights confirmed and licence chosen: MIT, copyright Jeffrey Slort (`LICENSE`)
- [x] README with a quick start, the "is crunner the right tool" section and the scope statement
- [x] Package comment (`doc.go`) for pkg.go.dev, and a compile-checked `ExampleNew`
- [x] `CHANGELOG.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, issue and pull request templates
- [x] `.gitignore` for the sample's database files; `.agents/` untracked (local tooling)
- [x] `openspec/README.md`; `add-cron-daemon` labelled a proposal and brought up to date with the library
- [x] References to the project's origin removed from the files in the repository
- [x] Guides: [migration](migration.md), [operations](operations.md), [the SQL store](sqlstore.md),
      [observability](observability.md), [testing](testing.md) and [benchmarks](benchmarks.md)
- [x] Supported Go versions: the one in `go.mod` and the latest release, enforced by CI
- [x] CI: lint, `govulncheck`, race-enabled tests on both Go versions, a container-backed job that cannot skip
      silently, and a nightly run of the five-day simulations

## For the maintainer

- [x] Require the CI checks on `main` in the repository settings (Settings, Rules or Branches): `Lint and
      dependencies`, `Tests (minimum Go)`, `Tests (latest Go)` and `Container-backed tests`
- [x] Enable private vulnerability reporting (Settings, Security), which `SECURITY.md` points to
- [ ] Tag the first release (suggested `v0.1.0`) once the pull request that adds this checklist is merged, and
      move the "Unreleased" heading of `CHANGELOG.md` to that version
- [ ] Delete the old merged `change/*` branches on the remote
- [ ] The git history still contains the author's email addresses and the early commits of the project; it was
      deliberately left as it is
