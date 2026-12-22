# Stage 22 test plan

- [x] **Release gate:** each vacuous case returns `not_configured` or `not_run`, never `pass`.

## Go
`internal/core/honest_checks_test.go`: verify states, deliverables none declared, dependents
vacuous cases, `check_done` state with zero files, no verify, out of scope, opt-in verify,
trunk, lint rule, startable/in_flight.

## Manual
Call `check_done` from an agent in a worktree with and without `run_verify`.
