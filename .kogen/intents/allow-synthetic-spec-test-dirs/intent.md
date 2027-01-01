# Allow synthetic fixtures in spec and test dirs

Slug: allow-synthetic-spec-test-dirs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Allow synthetic fixtures in spec and test dirs

### Problem

`allowsSyntheticValues()` in `build/private_info.go` only recognizes `/features/steps/`, `/testdata/`, and `/fixtures/` as synthetic-value directories. Test fixtures under `/spec/steps/`, `/spec/features/`, `/test/`, and `/tests/` trigger false positives when they contain synthetic credential assignments such as `Synthetic-long-password-81!`.

### Need

Expand `allowsSyntheticValues()` to recognize `/spec/steps/`, `/spec/features/`, `/test/`, and `/tests/` in addition to `/features/steps/`, `/testdata/`, and `/fixtures/`, and ensure `isSyntheticValue()` matches `syntheticMarkers` case-insensitively (for example, `Synthetic-long-password-81!`).

### Acceptance

1. `allowsSyntheticValues()` in `build/private_info.go` returns `true` for paths containing `/spec/steps/`, `/spec/features/`, `/test/`, or `/tests/` in addition to `/features/steps/`, `/testdata/`, and `/fixtures/`.
2. `isSyntheticValue()` in `build/private_info.go` matches `syntheticMarkers` case-insensitively, returning `true` for `Synthetic-long-password-81!`.
3. Unit tests in `build/` cover the new directory patterns and mixed-case synthetic marker values, and `go test ./build/...` passes.
