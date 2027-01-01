# Enable check reuse for passing baseline checks

Slug: enable-check-reuse-for-baseline
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Enable check reuse for passing baseline checks

Repo: `KogenWorks/kogen-build`

### Problem
Across the last 30 completed build runs, `reuse_shadow` evaluated 79 checks and matched 0 (`would_reuse=0`, `0.0s` saved). Meanwhile, `startup` consumed `3,826.2s` total (mean `127.5s`, p90 `399.2s`), with `baseline_checks` accounting for `3,615.9s` (94.5% of startup).

### Need
Inspect why `reuse_shadow` never matches recorded passing receipts (e.g., `reuse_sha256` or `check_identity` drift between runs) and fix the key generation or receipt lookup so passing baseline checks reuse verified green results when tree and environment identity match.

### Acceptance
1. On a repeat run with unchanged tree and check identity, `reuse_shadow` reports `would_reuse=true` and `agrees=true`.
2. Baseline check wall time drops on unchanged trees without skipping checks when inputs change.
