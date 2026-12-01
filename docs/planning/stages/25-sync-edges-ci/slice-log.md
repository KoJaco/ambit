# Stage 25 slice log

## 2026-12-01: implementation
- Staleness uses a content fingerprint at record time instead of timestamps, so editing the text (not the clock) clears it.
- Edge proofs are shown on the dependency, not gated. A gate needs a decision on which edges matter.
- Change notes widen nothing but the named paths, and only inside `check_done`; `check_scope` and `ambit check` are unchanged.
- Not done: 25.6 (needs a person and a second project).
