# Give the go-test check a 40-minute timeout

Slug: kogen-build-test-check-may-take-forty-minutes
Model: not applicable — this change edits one static check command string in .kogen/project.yaml and has no state machine
Acceptance:
- .kogen/intents/kogen-build-test-check-may-take-forty-minutes/acceptance.feature
- features/steps/kogen-build-test-check-may-take-forty-minutes__steps.js

Replace the command of the `go-test` check in `.kogen/project.yaml` with `GOFLAGS=-trimpath go test -timeout 40m ./...` so the `build` package tests can finish on the small 2-processor Linux lane host while a stuck test is still stopped and named. Every other line of `.kogen/project.yaml` stays byte for byte as it is, and no test is removed, skipped, shortened or changed. Making the suite faster is separate work.

The Build of `keep-scenarios-in-every-intent` met Go's built-in 10-minute package timeout before changing anything (591 seconds alone on one quiet processor, passing 600 seconds with anything else running while the running tests had run for 2 and 1 seconds). Keep this declaration line in `intent.md` word for word:

This change edits protected file .kogen/project.yaml: replace the command of the check go-test with the same command plus a 40-minute time guard, because Go's built-in 10 minutes stop the suite while it still makes progress.

This change edits protected file .kogen/intents/living-spec-checked-by-every-build/acceptance.feature: update the pinned go-test command line in the spec check order assertion to include -timeout 40m.

This change edits protected file .kogen/intents/validate-archives-before-adopting-them/acceptance.feature: update the pinned go-test command in the Existing checks table to include -timeout 40m.

This change edits protected file .kogen/intents/verify-preserved-archives-before-resuming/acceptance.feature: update the pinned go-test command in the Existing checks table to include -timeout 40m.

## Decisions
- Replace only the `run` command of the `go-test` check in `.kogen/project.yaml` with `GOFLAGS=-trimpath go test -timeout 40m ./...`, keeping its name `go-test`, its place between `vet` and `spec`, and every other line byte for byte unchanged (evidence: .kogen/project.yaml) (source: request)
- Do not remove, skip, shorten or change any test; making the suite faster is separate work (source: request)
- Update the three earlier Intent acceptance files that assert the exact `go-test` command in `.kogen/project.yaml` to expect `GOFLAGS=-trimpath go test -timeout 40m ./...`, keeping every other assertion unchanged (evidence: .kogen/intents/living-spec-checked-by-every-build/acceptance.feature; .kogen/intents/validate-archives-before-adopting-them/acceptance.feature; .kogen/intents/verify-preserved-archives-before-resuming/acceptance.feature) (source: request)
- Leave `Makefile` and the `make check` command unchanged, because the request scopes this change strictly to `.kogen/project.yaml` (evidence: .kogen/project.yaml; .kogen/intents/build-make-check-entry/acceptance.feature; .kogen/intents/kogen-build-check-all-failures/acceptance.feature) (source: request)
- Replace only the run command of the go-test check in .kogen/project.yaml with GOFLAGS=-trimpath go test -timeout 40m ./... (decision: D1, round 1) (constraint: The check keeps its name go-test and its place between vet and spec) (constraint: The command is exactly GOFLAGS=-trimpath go test -timeout 40m ./...) (constraint: Every other line of .kogen/project.yaml stays byte for byte as it is) (constraint: No test is removed, skipped, shortened or changed) (evidence: .kogen/project.yaml) (source: request)
- Update the three earlier acceptance files that pin the exact go-test command of .kogen/project.yaml to expect GOFLAGS=-trimpath go test -timeout 40m ./... (decision: D2, round 1) (constraint: Change only the pinned go-test command string in each listed earlier acceptance file) (constraint: Keep every other assertion in those earlier acceptance files unchanged and as strict as it is) (evidence: .kogen/intents/living-spec-checked-by-every-build/acceptance.feature; .kogen/intents/validate-archives-before-adopting-them/acceptance.feature; .kogen/intents/verify-preserved-archives-before-resuming/acceptance.feature) (source: request)
- Leave Makefile and the already-stale .kogen/project.yaml SHA-256 assertion in build-make-check-entry unchanged (decision: D3, round 1) (constraint: Do not change Makefile or the make check scenarios in build-make-check-entry or kogen-build-check-all-failures) (evidence: .kogen/project.yaml; .kogen/intents/build-make-check-entry/acceptance.feature; .kogen/intents/kogen-build-check-all-failures/acceptance.feature) (assumption: shasum -a 256 .kogen/project.yaml printed 5e2060b3e8ce69c6be903db8c7d3fb2d2a4e942ad7856422546597a35e6928aa, which already differs from the hash pinned by build-make-check-entry) (source: request)

## Source comparison
- `.kogen/project.yaml` `go-test` command: currently `GOFLAGS=-trimpath go test ./...`; changed to `GOFLAGS=-trimpath go test -timeout 40m ./...`; every other line stays byte for byte unchanged.
- Required non-secret literals preserved verbatim: `go-test`, `build`, `keep-scenarios-in-every-intent`, `intent.md`, `GOFLAGS=-trimpath go test -timeout 40m ./...`, `.kogen/project.yaml`.
- Earlier Intents `living-spec-checked-by-every-build`, `validate-archives-before-adopting-them` and `verify-preserved-archives-before-resuming`: their acceptance assertions pinning the `go-test` command in `.kogen/project.yaml` are updated via the protected-edit declarations above.
- Earlier Intents `build-make-check-entry` and `kogen-build-check-all-failures`: left untouched; their `make check` scenarios test `Makefile` rather than `.kogen/project.yaml`, and the SHA-256 of `.kogen/project.yaml` pinned by `build-make-check-entry` was already stale on HEAD before this change.

## Tests
- The `go-test` check keeps its name, its order and runs `GOFLAGS=-trimpath go test -timeout 40m ./...`: scenario "The go-test check runs with a 40-minute timeout" (scenario)
- Every other line of `.kogen/project.yaml` stays byte for byte unchanged: scenario "The go-test command line is the only changed line in project configuration" (scenario)

## Feasibility
- none
