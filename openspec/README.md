# OpenSpec in this repository

crunner's behaviour is specified, and its changes are planned, with [OpenSpec](https://github.com/Fission-AI/OpenSpec).
You do not need it to use the library; it is here so that you can see what the library promises and why it
works the way it does.

| Path | What it holds |
|---|---|
| `specs/` | The current requirements, one folder per area (schedules, task execution, state persistence, telemetry, ...). Each requirement has scenarios in WHEN/THEN form, and most scenarios are tests in the repository. |
| `changes/` | Changes that are planned or in progress. A change is a folder with `proposal.md` (why and what), `design.md` (how, and the alternatives that were rejected), spec deltas and `tasks.md`. |
| `changes/archive/` | Finished changes, with the date they were archived. They are the history of why the library looks as it does. |
| `config.yaml` | The project context and the rules the change documents follow. |

`changes/add-cron-daemon` is a **proposal**: a plan for a cron-replacement daemon built on the library. It is not
implemented and is not part of the library.

See [CONTRIBUTING.md](../CONTRIBUTING.md) for how changes are made.
