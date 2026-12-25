# Scope pre-failing check names to requirements

Slug: scope-pre-failing-checks
Model: not applicable — the change narrows check-name scope matching in build/baseline.go by excluding two markdown sections and adds no state
Acceptance:
- .kogen/intents/scope-pre-failing-checks/acceptance.feature
- features/steps/scope-pre-failing-checks__steps.js
- features/steps/scope-pre-failing-checks__driver/probe_test.go.txt

In `build/baseline.go`, `outOfScopePreFailing` currently matches a pre-failing check's name against the entire `IntentText`. Because shaped Intents routinely cite configured checks under `## Source comparison` and `## Tests`, an unrelated pre-failing check mentioned only in those non-requirement sections is misclassified as in scope, disabling `preFailingLast` and `preFailingStop` and sending the builder into repeated repair rounds that end in `candidate/no_progress` instead of stopping at pass 1 with `environment/repo_pre_failing`.

Derive requirement scope text from `IntentText` via `intentScopeText` in `build/baseline.go` by excluding level-2 markdown sections whose trimmed, case-insensitive heading is `source comparison` or `tests`, while keeping the preamble, Decisions, Proof size, Feasibility, Out of scope, and any other section. In `outOfScopePreFailing`, match the pre-failing check name against that scope text only. Keep matching of file paths from the check's command and output on the whole `IntentText`, so a failing test file named only under `## Tests` stays in scope.

Accepted consequence: when an Intent names a pre-failing check only under Source comparison or Tests and names none of its failing files anywhere, the Build stops as `repo_pre_failing` instead of repairing it, even if its requirements ask in other words to restore that check.

Add `TestFailingCheckBuildOutOfScopeNamedInNonRequirementSections` and `TestOutOfScopePreFailingScope` in `build/failing_check_test.go` so that:

    go test ./build -run '^TestFailingCheckBuildOutOfScopeNamedInNonRequirementSections$' -v -count=1 | grep -- '--- PASS'
    go test ./build -run '^TestOutOfScopePreFailingScope$' -v -count=1 | grep -- '--- PASS'

both exit 0.

Unchanged: pre-failing checks named in the preamble, Decisions, or another requirement section, or whose failing file paths appear anywhere in `IntentText`, stay in scope for builder repair; regressions on checks that passed at baseline remain candidate failures; all-green builds, baseline start notices, machine-readable pre-failing fields, and resume checkpoints stay as today. Earlier Intents under `.kogen/intents/` (including `build-names-check-failing-before-edits`, whose fixtures under `features/` place in-scope check names in the preamble) are history and remain unchanged, and unit tests stay green.

## Proof size
- The acceptance uses a Go driver overlaid into package `build`, because no existing step runs a Build with a pre-failing check named only under Source comparison and Tests or exercises `outOfScopePreFailing` per section, and the named unit tests do not exist before the Build.

## Decisions
- In build/baseline.go, derive requirement scope text from IntentText via intentScopeText by excluding level-2 markdown sections whose trimmed, case-insensitive heading is source comparison or tests while keeping the preamble, Decisions, Proof size, Feasibility, Out of scope, and any other section, and match pre-failing check names in outOfScopePreFailing against that scope text only (decision: D1, round 1) (constraint: exclude only level-2 markdown sections whose trimmed case-insensitive heading is source comparison or tests) (constraint: keep the preamble, Decisions, Proof size, Feasibility, Out of scope, and any other section in scope for check-name matching) (evidence: build/baseline.go) (source: request)
- Keep failing-file matching in outOfScopePreFailing on the whole IntentText so a failing file path named only under Tests stays in scope, while accepting that a pre-failing check named only under Source comparison or Tests with none of its failing files named anywhere stops at pass 1 with environment/repo_pre_failing and 0 repair rounds instead of looping into candidate/no_progress (decision: D2, round 1) (constraint: match failing file paths from check commands and outputs against the whole IntentText) (constraint: stop at pass 1 with environment/repo_pre_failing and 0 repair rounds when a pre-failing check is named only in excluded sections and none of its failing files appear anywhere in IntentText) (evidence: build/baseline.go) (source: request)
- Add TestFailingCheckBuildOutOfScopeNamedInNonRequirementSections and TestOutOfScopePreFailingScope in build/failing_check_test.go covering pass-1 repo_pre_failing stop for excluded-section check names, per-section check-name scope, and whole-Intent failing-file matching (decision: D3, round 1) (constraint: add TestFailingCheckBuildOutOfScopeNamedInNonRequirementSections in build/failing_check_test.go) (constraint: add TestOutOfScopePreFailingScope in build/failing_check_test.go) (evidence: build/failing_check_test.go; build/baseline.go) (source: request)
- Keep existing behavior unchanged for in-scope pre-failing checks, regressions on checks that passed at baseline, all-green builds, baseline start notices, machine-readable pre-failing fields, resume checkpoints, and earlier Intents including build-names-check-failing-before-edits (decision: D4, round 1) (constraint: do not edit earlier Intents under .kogen/intents/ or their step files under features/) (constraint: preserve regressions as candidate failures, all-green builds, baseline start notices, machine-readable pre-failing fields, and resume checkpoints) (evidence: build/failing_check_test.go; build/standalone_test.go; .kogen/intents/build-names-check-failing-before-edits/intent.md; features/steps/build-names-check-failing-before-edits__driver/fixture.go.txt) (source: request)

## Source comparison
- addressed: derive requirement scope text from `IntentText` via `intentScopeText` in `build/baseline.go` excluding level-2 markdown sections `source comparison` and `tests` (trimmed, case-insensitive) while keeping preamble, Decisions, Proof size, Feasibility, Out of scope, and any other section, and match pre-failing check names in `outOfScopePreFailing` against that scope text only so `preFailingLast` and `preFailingStop` work without looping into `candidate/no_progress` — `intent.md` D1, `acceptance.feature` scenarios 1 and 2.
- addressed: keep failing-file matching on the whole `IntentText` so a failing file named only under `tests` stays in scope, with the accepted consequence that a pre-failing check named only under `source comparison` or `tests` with no failing files named stops as `environment/repo_pre_failing` (`repo_pre_failing`) — `intent.md` D2, `acceptance.feature` scenarios 1 and 2.
- addressed: add `TestFailingCheckBuildOutOfScopeNamedInNonRequirementSections` and `TestOutOfScopePreFailingScope` in `build/failing_check_test.go` and satisfy `go test ./build -run '^TestFailingCheckBuildOutOfScopeNamedInNonRequirementSections$' -v -count=1 | grep -- '--- PASS'` and `go test ./build -run '^TestOutOfScopePreFailingScope$' -v -count=1 | grep -- '--- PASS'` — `intent.md` prose, D3, `## Tests`.
- addressed: unchanged consumers across `features/` and `.kogen/intents/` (`build-names-check-failing-before-edits`), regressions, all-green builds, start notices, machine-readable pre-failing fields, and resume checkpoints — `intent.md` D4.
- context: request provenance references branch `lab/scope-pre-failing-checks-20261225` and lab experiment `pre-failing-check-named-in-intent-20261225`; all requirements and acceptance expectations are stated directly in this Intent and decidable from the checkout.

## Tests
- Pre-failing check named only in excluded sections stops at pass 1 with environment/repo_pre_failing, 0 repair rounds, and other checks passing: add `TestFailingCheckBuildOutOfScopeNamedInNonRequirementSections` in `build/failing_check_test.go` and scenario 1 of `acceptance.feature` (integration)
- Scope is decided per section for check names and on the whole IntentText for failing files: add `TestOutOfScopePreFailingScope` in `build/failing_check_test.go` and scenario 2 of `acceptance.feature` (unit)
- In-scope pre-failing checks, baseline regressions, all-green builds, start notices, machine-readable pre-failing fields, and resume checkpoints remain unchanged: existing tests in `build/failing_check_test.go` and `build/standalone_test.go` (existing)

## Feasibility
- none
