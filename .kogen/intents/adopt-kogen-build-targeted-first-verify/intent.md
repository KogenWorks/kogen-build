# Adopt targeted-first verify in kogen-build

Slug: adopt-kogen-build-targeted-first-verify
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Adopt targeted-first verify in kogen-build
### Problem
Build and Verify currently run the full check suite on every attempt, which adds unnecessary wall time when targeted checks can fail fast.

### Need
Adopt targeted-first verification in `kogen-build` so targeted checks run before the full suite, cutting Build and Verify wall time while preserving full verification on passing targeted runs.

### Acceptance
1. Targeted checks run first during `kogen-build` verification and short-circuit on failure before running the full suite.
2. When targeted checks pass, the full verification suite runs and must pass.
