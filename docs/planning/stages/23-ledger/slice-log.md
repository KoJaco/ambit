# Stage 23 slice log

## 2026-12-01: implementation
- Ledger committed under `.arch/ledger/`, one file per record, microsecond ids strictly increasing per process.
- Gate also requires an approve review for review-required or high-risk nodes and passing verify evidence when verify commands exist. Agents already could not mark such nodes done; humans now need an override.
- Not done: commit-tied evidence, SSE event.
