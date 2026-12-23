# Runbook: CI

Workflow: `.github/workflows/ci.yml` (runs on pull requests and pushes to `main`; superseded
runs on the same ref are cancelled). Dependabot (`.github/dependabot.yml`) opens weekly updates
for GitHub Actions, Go modules, and npm in `frontend/` and `npm/`. CI never publishes or
releases anything; see [release.md](release.md).

| Job | Checks | Run locally |
| --- | --- | --- |
| `go` | build, vet, tests with the race detector | `go build ./... && go vet ./... && go test ./... -race -count=1` |
| `lint (informational)` | prints files `gofmt -l` would change; never fails | `gofmt -l .` |
| `frontend` | `npm ci`, typecheck, vitest | `cd frontend && npm ci && npm run typecheck && npx vitest run` |
| `shim` | the npx shim tests (`npm/`) | `cd npm && node --test` |
| `build-smoke` | `make build VERSION=ci`, then serves the binary and checks `/` and `/node/x` return HTML and `/nodes/zzz` returns JSON 404 | `make build VERSION=ci && scripts/ci-smoke.sh` |
| `release-dry-run` | push to `main` only: `ALLOW_DIRTY=1 scripts/release.sh 0.0.0-ci`, expects 6 binaries and a 6-line `checksums.txt` | same command; afterwards restore `npm/checksums.json` and `npm/package.json` with git, and clean `bin/release` |

`go` uses `go-version-file: go.mod`, so the toolchain follows `go.mod`.

## Why lint is informational

The repo has pre-existing `gofmt` findings and no linter config. Gating on them would block
unrelated work, and fixing them is a separate, drive-by diff. The job reports the list so it
can be cleaned up in a dedicated change, after which it can become a required check.

## Package managers

The repo uses npm with a single `package-lock.json` (in `frontend/`). Do not add other
lockfiles. The published shim is zero-dependency CommonJS, so `npx`, `pnpm dlx`, `yarn dlx`
and `bunx` all run it.

## Posting verify results to the ledger (your app's CI, not ambit's)

A project that uses ambit can have its own CI record verify runs as evidence, so a reviewer or
the done gate sees what ran, on which commit, with what result:

```yaml
- name: Run and record the node's checks
  run: |
    set +e
    go test ./internal/billing/... ; r=$?
    result=passed; [ $r -ne 0 ] && result=failed
    ambit ledger post --kind verify_run --node billing --command "go test ./internal/billing/..." \
      --result $result --commit "$GITHUB_SHA" --by ci
    exit $r
- name: Commit the ledger records
  run: git add .arch/ledger && git commit -m "ledger: CI verify run" && git push
```

Prefer observations for new CI jobs: they carry the source, the state (including `not_runnable`
with a reason) and the commit range, and record that nothing ran as `not_configured` instead of
omitting it:

```yaml
- name: Record the whole-repo run at the merge commit
  run: |
    # repo_verify in .arch/config.json lists the commands; the checkout must be at the merge commit
    ambit ledger post --kind merge --node billing --commit "$GITHUB_SHA" --branch "$GITHUB_HEAD_REF" --by ci
```

`ambit ledger post` only appends a new file under `.arch/ledger/` (one file per record, so
parallel jobs do not conflict). The command string must equal the node's `verify` entry for the
done gate to count it. CI can post `verify_run`, `finding` and `review` records; it cannot post
overrides. The local HTTP API refuses `verify_run`, so this CLI is the only way to record a run
that ambit did not execute itself. Treat who may push to `.arch/ledger/` like any other commit
right: the ledger is evidence for a person to read, not a security boundary.
