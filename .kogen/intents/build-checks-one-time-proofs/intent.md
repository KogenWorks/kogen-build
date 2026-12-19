# Run one-time proofs during Build verification

Slug: build-checks-one-time-proofs
Model: not applicable — one-time proofs are stateless shell commands evaluated in each verification pass and recorded as check results; no new persisted Build state machine transitions are added.
Acceptance:
- .kogen/intents/build-checks-one-time-proofs/acceptance.feature
- features/steps/build-checks-one-time-proofs__steps.js
- features/steps/build-checks-one-time-proofs__driver/witness_test.go.txt

Build evaluates one-time proofs declared in `intent.md` under a `## One-time proofs` heading, where each bullet line has the form `- <name>: `<command>`` and runs in the repository root, exiting 0 when the removed item is absent and nonzero while it is still present. Example proof lines under that heading:

    - orphaned draft authority test file is absent: `test ! -e shape/draft_authority_test.go`
    - obsolete excerpt tests are absent: `! grep -nE 'TestExcerpt|TestContextIndex' shape/context_test.go`

Previously, Build failed on a pure-removal package without `acceptance.feature` before the builder ran with `controller/internal_error: open <checkout>/.kogen/intents/remove-unused-context-index/acceptance.feature: no such file or directory` (exit 70), and never evaluated one-time proofs.

Build accepts an approved package with no `acceptance.feature` and an empty `Acceptance:` list when its Intent declares at least one valid one-time proof. For such a pure-removal package, there is nothing of this Intent's own for the acceptance runner to execute; the repository's configured checks and other Intents' acceptance tests run as they do today. In every verification pass, after the builder's edits, Build runs every one-time proof of the Intent in the repository root. A proof that exits nonzero fails the pass: the builder receives the proof's name, command and output and repairs it like any failing check. A candidate lands only when every one-time proof passed on the final tree.

A package with both kept scenarios (`acceptance.feature`) and one-time proofs enforces both: the scenarios as today, and every one-time proof. Build adds no file to the repository for a one-time proof. The Build's result lists each one-time proof and its outcome, and a stop caused by a failing one-time proof names the failing proof and its command in its output.

A package with no `acceptance.feature` and no valid one-time proof is refused before starting a run with a structured refusal naming `.kogen/intents/<slug>/acceptance.feature`, not an internal error (not exit 70).

Where consumed libraries (`kogen-coordinator`, `kogen-verification`, `kogen-review`) still require `acceptance.feature` on disk, Build handles pure-removal packages at its call sites without writing any file into the checkout and without adding any dependency on Shape, and states in the Build notes what should change in `kogen-coordinator` (`project.CheckIntent`), `kogen-verification` (`verify.Verify`, `verify.Pass.Complete`, `verify.Readiness.Check`), and `kogen-review` (`review.Independent`).

## Proof size
- `features/steps/build-checks-one-time-proofs__driver/witness_test.go.txt` is used because observing `build.Build` on custom one-time-proof Intents with a scripted provider, sample Git repository, independent review and second-round request inspection requires a Go `-overlay` witness in `package build` reusing `newEnv` and `fakeProvider`; no existing Cucumber step in this repository exercises `build.Build` on one-time-proof Intents.

## Decisions
- Accept an approved pure-removal Intent with no acceptance.feature, an empty Acceptance: list, and at least one valid one-time proof under ## One-time proofs, and refuse an Intent with no acceptance.feature and no valid one-time proof as a structured intent refusal naming .kogen/intents/<slug>/acceptance.feature before starting a run instead of an internal error (decision: D1, round 1) (evidence: build/build.go; build/builder.go) (source: request)
- Run every one-time proof of the Intent in the repository root during every verification pass and record each proof as a check result (name, command, status, output), marking the pass failed when any proof exits nonzero so the builder receives the proof's name, command and output for repair, the Build's result lists each proof and its outcome, and no file is added to the repository (decision: D2, round 1) (evidence: build/build.go; build/goal.go; build/commit.go; build/stop.go; cmd/kogen-build/main.go) (source: request)
- Handle consumed library acceptance.feature requirements at Build's call sites without writing any file into the checkout and without depending on Shape: run pure-removal verification passes and completeness checks without opening acceptance.feature, and isolate independent review's feature read outside the checkout when acceptance.feature is absent (decision: D3, round 1) (evidence: build/build.go; build/state.go; build/host.go; consumes/kogen-verification/verify_test.go; consumes/kogen-verification/pass_test.go; consumes/kogen-review/material_test.go) (source: request)

## Source comparison
- Addressed: pure-removal packages without `acceptance.feature` and with an empty `Acceptance:` list plus `## One-time proofs` (`- <name>: `<command>``) are accepted and land when proofs pass; source Request Problem, Need 1, Need 4, Need 5, Acceptance 1; contract prose, D1, D2, Scenario "A pure removal builds and lands".
- Addressed: every verification pass evaluates each one-time proof in the repository root and nonzero exit fails the pass, blocks landing, reports the failing proof's name, command and output, and returns it to the builder for repair; source Request Need 2, Acceptance 2, Acceptance 3; contract prose, D2, Scenarios "A failing one-time proof blocks landing" and "A failing proof is given back for repair".
- Addressed: packages with both kept scenarios and one-time proofs enforce both before landing; source Request Need 3, Acceptance 4; contract prose, D2, Scenario "Kept scenarios and one-time proofs are both checked".
- Addressed: packages with neither `acceptance.feature` nor valid one-time proofs are refused plainly naming the missing acceptance file instead of an internal error; source Request Need 6, Acceptance 5; contract prose, D1, Scenario "A package with neither is refused plainly".
- Addressed: consumed library refusals on missing `acceptance.feature` are handled honestly at Build's call sites without adding a dependency on Shape, with required upstream changes noted; source Request Need 7; contract prose, D3.

## Tests
- Parsing one-time proofs from intent text and validating pure-removal or missing-acceptance packages: focused unit tests of the parser and validator (unit)
- Pure-removal Build lands without adding files and lists each one-time proof outcome: acceptance scenario and integration test in build (scenario)
- Failing one-time proof blocks landing and reports its name and command: acceptance scenario and integration test in build (scenario)
- Failing one-time proof is fed back to the builder for repair in the next round: acceptance scenario and integration test in build (scenario)
- Package with both kept scenarios and one-time proofs enforces both before landing: acceptance scenario and integration test in build (scenario)
- Package with neither acceptance feature nor valid one-time proofs is refused plainly without an internal error: acceptance scenario and integration test in build (regression)

## Feasibility
- none
