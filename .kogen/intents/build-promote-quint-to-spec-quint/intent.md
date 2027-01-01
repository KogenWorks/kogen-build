# Promote Quint models into spec/quint/

Slug: build-promote-quint-to-spec-quint
Model: not applicable — stateless file promotion and path lookup changes with no new persistent state machine
Acceptance:
- .kogen/intents/build-promote-quint-to-spec-quint/acceptance.feature
- features/steps/build-promote-quint-to-spec-quint__steps.js

`kogen-build` (`build/maintained.go`, `build/builder.go`) replaces `.kogen/models/<slug>/model.qnt` and `model.json` storage with living Quint models directly under `spec/quint/*.qnt`.

- `promoteModel` and `promoteOwner` in `build/maintained.go` write the approved model bytes directly to `spec/quint/*.qnt` (updating an existing matching file in place or creating a new `.qnt` file under `spec/quint/` without `model.json`).
- `maintainedModels()` in `build/maintained.go` discovers and verifies regular `*.qnt` files under `spec/quint/`, ignoring `.kogen/models/`, and refuses non-regular `*.qnt` entries.
- `brief()` in `build/builder.go` reads the living `spec/quint/*.qnt` model instead of `project.ModelPath(b.Slug)` (`.kogen/intents/<slug>/model.qnt`) when a living model exists.
- Zero `.kogen/models/` files are created or committed by `kogen-build`.

## Decisions
- Stateful builds update `spec/quint/*.qnt` in place instead of writing to `.kogen/models/<slug>/` and create no `model.json` (evidence: build/maintained.go) (source: request)
- `maintainedModels()` discovers and verifies `spec/quint/*.qnt` without requiring `model.json`, refusing non-regular `*.qnt` entries (evidence: build/maintained.go) (source: request)
- `builder.go` `brief()` reads the living `spec/quint/*.qnt` model when present, falling back to `project.ModelPath(b.Slug)` when no living model exists yet, keeping the `# model.qnt` heading (evidence: build/builder.go; build/testdata/context-golden.json) (source: request)
- `owner()` resolves an existing `spec/quint/<module>.qnt` regular file so `build/replay.go` keeps working with living models (evidence: build/replay.go; build/maintained.go) (source: request)
- Zero `.kogen/models/` files are created or committed by `kogen-build` (source: request)

## Source comparison
- `build/maintained.go`: replaces `.kogen/models/<slug>/model.qnt` + `model.json` in `promoteModel`, `promoteOwner`, `owner`, and `maintainedModels` with `spec/quint/*.qnt`.
- `build/builder.go`: updates `brief()` to read the living `spec/quint/*.qnt` model before `project.ModelPath(b.Slug)` (`.kogen/intents/<slug>/model.qnt`).
- `build/maintained_test.go`: existing tests pinning `.kogen/models/` must be updated to `spec/quint/*.qnt` in the same change.
- `build/blocker_test.go`: existing test fixture referencing `.kogen/models/m/model.qnt` can be updated or kept as an arbitrary path string.
- `spec/README.md`: prose note currently references `.kogen/models/`; update it to `spec/quint/` when updating living documentation.

## Proof size
A temporary Go test file applied with `go test -overlay` from `features/steps/build-promote-quint-to-spec-quint__steps.js` is used because `promoteModel`, `maintainedModels`, `owner`, and `brief` are unexported in package `build` and no existing step file or CLI flag invokes them in isolation.

## Tests
- Updating an existing living model in `spec/quint/` in place: `TestSuccessiveModelIntentsKeepIndependentSpecifications` in `build/maintained_test.go` (integration)
- Promoting a new model into `spec/quint/` with zero `.kogen/models/` files and no `model.json`: `TestPromoteEmptyDirectoryUsesApprovedModel` in `build/maintained_test.go` (integration)
- Discovering and verifying `spec/quint/*.qnt` in `maintainedModels()` and refusing non-regular entries: `TestMaintainedModelsDiscovery` in `build/maintained_test.go` (unit)
- `builder.go` `brief()` reading the living `spec/quint/*.qnt` model: focused scenario in `acceptance.feature` (scenario)
- Resuming a build verifies maintained `spec/quint/*.qnt` models: `TestResumeVerifiesMaintainedModel` in `build/maintained_test.go` (integration)

## Feasibility
- none
