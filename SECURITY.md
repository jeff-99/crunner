# Security policy

## Supported versions

crunner is pre-1.0. Security fixes go into the latest release only.

## Reporting a vulnerability

Please do not open a public issue for a vulnerability. Report it privately with GitHub's
["Report a vulnerability"](https://github.com/jeff-99/crunner/security/advisories/new) form on the repository's
Security tab (private vulnerability reporting).

Include what you found, the version or commit, and how to reproduce it. You can expect an acknowledgement
within a few days and a fix or an assessment as soon as it can be made. A fix is released together with a
GitHub security advisory, and you are credited unless you prefer not to be.

## Scope

crunner is a library that runs inside the host's process. It does not open network connections, parse
untrusted input or run subprocesses itself. The things worth reporting are, for example:

- a way to make the scheduler run a task at the wrong time or twice at once, with data loss or duplication as a consequence;
- a flaw in the SQL store that allows SQL injection or corrupts another task's state (table names come from a prefix that is validated to letters, digits and underscores, and every value is a bound parameter);
- a vulnerable dependency that the library's own code reaches.

`govulncheck` runs on every pull request.
