# Report pre-failing repo checks without repair

Slug: build-names-check-failing-before-edits
Model: .kogen/intents/build-names-check-failing-before-edits/model.qnt invariants=NoRepairForOutOfScopePreFailing,DistinctOutcomePreservesEdits,RegressionIsCandidateFailure,InScopePreFailingCanLand seed=1 samples=200 steps=20
Acceptance:
- .kogen/intents/build-names-check-failing-before-edits/acceptance.feature
- features/steps/build-names-check-failing-before-edits__steps.js
- features/steps/build-names-check-failing-before-edits__driver/run.js
- features/steps/build-names-check-failing-before-edits__driver/fixture.go.txt

When a repository's configured check is already failing on the untouched tree at Build start (`build/baseline.go`), report it plainly at the start of the Build output and in the Build's machine-readable result (`result.json` and `build.Outcome` / standalone JSON): name the failing check and state that it failed before any edit, without naming passing checks as failing or adding any pre-failing field for passing checks. When every configured check passes on the untouched tree, emit no pre-failing notice or field and match existing behavior.

Do not ask the builder to repair a check that was already failing before any edit unless the approved Intent's scope names that check or its failing files. Ensure every other configured check still runs and any regression is detected even when an out-of-scope pre-failing check fails. Spend zero repair rounds on out-of-scope pre-failing checks and do not edit unrelated files for them.

When an out-of-scope pre-failing check is still failing at the end while the Intent's acceptance scenarios and every other check pass, end the Build with a distinct non-candidate outcome stating that the repo's own check was failing before the Build and is not attributed to the candidate, leaving the candidate's edits and checkpoint in place for a later resume (`build/goal.go`, `build/route.go`, `build/stop.go`).

Keep existing behavior unchanged for: (1) a check that passed on the untouched tree and fails after the Build's edit (still repaired by the builder and ends as a candidate failure if unresolved); (2) a repo with every check passing at start (no pre-failing notice or field, lands as before); and (3) an Intent whose approved scope names the pre-failing check or its failing files (builder is asked to repair it and the Build lands when the check passes). This change replaces the previous behavior in `build/baseline.go`, `build/goal.go`, and `build/route.go` that sent repair rounds for unrelated pre-failing checks and ended as `candidate/no_progress`; update the superseded unrelated-failure expectations in `build/failing_check_test.go`.

## Decisions
- Announce any configured check failing on the untouched tree at the start of Build output naming the failing check and stating it failed before any edit without naming passing checks as failing, and mark only pre-failing checks in the machine-readable result with a field showing they failed before any edit, omitting both notice and field when all checks pass at start. (decision: D1, round 1) (constraint: do not name passing checks as failing in the start notice) (constraint: omit pre-failing fields and notices when every check passes on the untouched tree) (evidence: build/baseline.go; build/stop.go; build/hooks.go; build/build.go; cmd/kogen-build/main.go) (source: request)
- Do not ask the builder to repair a check that was already failing before any edit unless the approved Intent's scope names that check or its failing files, spending zero repair rounds on out-of-scope pre-failing checks and leaving unrelated files untouched. (decision: D2, round 1) (constraint: zero repair rounds attributed to out-of-scope pre-failing checks) (constraint: still ask the builder to repair a pre-failing check when the approved Intent scope names the check or its failing files) (evidence: build/baseline.go; build/goal.go; build/route.go; build/checkreuse.go; build/builder.go) (source: request)
- When an out-of-scope pre-failing check is still failing after verification while acceptance scenarios and every other check pass, stop the Build with a distinct non-candidate outcome stating the repo's own check was failing before the Build and is not attributed to the candidate, keeping the candidate's edits and checkpoint for a later resume. (decision: D3, round 1) (constraint: do not attribute persistent out-of-scope pre-failing checks to the candidate) (constraint: keep candidate edits and checkpoint for a later resume) (constraint: do not land while a configured check still fails) (evidence: build/goal.go; build/route.go; build/stop.go; build/envfailure.go; build/resume.go) (source: request)
- Preserve existing behavior for regressions on checks that passed on the untouched tree, for all-green repos, and for Intents scoped to fix a pre-failing check, replacing the superseded unrelated-failure expectations in build/failing_check_test.go. (decision: D4, round 1) (constraint: preserve candidate failure and repair rounds for checks that passed on the untouched tree) (constraint: preserve all-green output and result format) (evidence: build/failing_check_test.go; build/baseline.go; build/goal.go; build/route.go) (source: request)

## Source comparison
- addressed: start notice naming pre-failing check and stating it failed before any edit without naming passing check (Need 1, Acceptance 1) — `intent.md` D1, `acceptance.feature` scenario 1.
- addressed: machine-readable result listing pre-failing check by name with a field showing it failed before any edit and no such field for passing checks (Need 1, Acceptance 2) — `intent.md` D1, `acceptance.feature` scenario 2.
- addressed: distinct non-candidate outcome when pre-failing check still fails at end while acceptance and every other check pass, keeping candidate edits for later resume (Need 2, Acceptance 3) — `intent.md` D3, `acceptance.feature` scenario 3, `model.qnt` `DistinctOutcomePreservesEdits`.
- addressed: zero repair rounds for out-of-scope pre-failing check and no unrelated file edits (Need 3, Acceptance 4) — `intent.md` D2, `acceptance.feature` scenario 4, `model.qnt` `NoRepairForOutOfScopePreFailing`.
- addressed: regression on a check that passed on untouched tree still ends as candidate failure with repair rounds (Need 4, Acceptance 5) — `intent.md` D4, `acceptance.feature` scenario 5, `model.qnt` `RegressionIsCandidateFailure`.
- addressed: all-green repo carries no pre-failing notice or field and behaves as before (Need 4, Acceptance 6) — `intent.md` D1 and D4, `acceptance.feature` scenario 6.
- addressed: Intent whose approved scope names the pre-failing check or its failing files asks builder to repair it and lands on pass (Need 4, Acceptance 7) — `intent.md` D2 and D4, `acceptance.feature` scenario 7, `model.qnt` `InScopePreFailingCanLand`.
- preserved: mechanism left to the builder; no invented literal field or outcome names mandated by the contract.

## Tests
- Pre-failing check start notice names failing check as failing before any edit and omits passing check: integration test in `build/failing_check_test.go` and scenario 1 of `acceptance.feature` (integration)
- Machine-readable result marks only pre-failing check as failing before any edit: integration test in `build/failing_check_test.go` and scenario 2 of `acceptance.feature` (integration)
- Persistent out-of-scope pre-failing check ends with distinct non-candidate outcome and preserves edits and checkpoint for resume: update `TestFailingCheckBuildUnrelated` in `build/failing_check_test.go` and scenario 3 of `acceptance.feature` (regression)
- Builder receives zero repair rounds and edits no unrelated file for out-of-scope pre-failing check: integration test in `build/failing_check_test.go` and scenario 4 of `acceptance.feature` (integration)
- Check passing on untouched tree that fails after edit remains a candidate failure with repair rounds: existing `TestFailingCheckBuildRegression` in `build/failing_check_test.go` and scenario 5 of `acceptance.feature` (existing)
- All-green repo emits no pre-failing notice or field and lands unchanged: scenario 6 of `acceptance.feature` and existing `build/` tests (existing)
- In-scope pre-failing check named by approved Intent is repaired by builder and lands: update `TestFailingCheckBuildRepair` and `TestFailingCheckBuildEvidence` in `build/failing_check_test.go` and scenario 7 of `acceptance.feature` (integration)

## Feasibility
- none
