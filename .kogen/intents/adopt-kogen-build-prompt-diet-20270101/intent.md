# Trim Build prompt and apply clearlate

Slug: adopt-kogen-build-prompt-diet-20270101
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Trim Build prompt and apply clearlate

### Problem
`kogen-build` sends an oversized Build system prompt and retains stale context late in the run, increasing wall time and output token spend. Lab experiment `build-system-prompt-diet-gemini-20270101` (WIN) measured 24.34% faster wall time and 38.92% fewer output tokens with the trimmed Build prompt and `clearlate`.

### Need
Adopt the trimmed Build system prompt and `clearlate` behavior in `kogen-build` as the default Build path.

### Acceptance
1. `kogen-build` uses the trimmed Build system prompt by default.
2. `clearlate` is enabled in the default `kogen-build` execution path.
3. Existing `kogen-build` tests pass and verify the trimmed prompt and `clearlate` behavior.
