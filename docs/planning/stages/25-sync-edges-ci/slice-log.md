# Stage 25 slice log

## 2026-12-01: implementation
- Staleness uses a content fingerprint at record time instead of timestamps, so editing the text (not the clock) clears it.
- Edge proofs are shown on the dependency, not gated. A gate needs a decision on which edges matter.
- Change notes widen nothing but the named paths, and only inside `check_done`; `check_scope` and `ambit check` are unchanged.
- Not done: 25.6 (needs a person and a second project).
- Review fixes: change notes are exact repo paths and cover only shared-manifest or unowned files (never another node's files); the worst edge-proof result wins; CLI posts are stamped `cli`, need `--commit` for verify runs and reject unknown flags; stray `text_hashes`, `from` and `to` are dropped on write. Documented the text-sync limits instead of fixing them (fingerprint scope, rename, no explicit close).
