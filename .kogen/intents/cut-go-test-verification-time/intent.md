# Cut go-test verification wall time

Slug: cut-go-test-verification-time
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Cut go-test verification wall time

Repo: `KogenWorks/kogen-build`

### Problem
`kogen-build:go-test` ran 3 times across the last 30 completed runs with mean `686.3s`, max `784.4s`, and sum `2,058.9s`.

### Need
Enable Go test caching where determinism allows, scope `-count=1` only to packages that require uncached execution, and avoid re-running unchanged heavy integration tests across repeated passes.

### Acceptance
1. Second verification pass on unchanged packages completes via Go test cache without re-running unaffected tests.
2. Mean `go-test` wall time decreases with no reduction in failure detection.
