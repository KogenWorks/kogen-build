# Restore staged entries after each agent round

Slug: build-commits-after-an-agent-stages-files
Model: not applicable — the change restores one index snapshot per agent round and adds no interacting states.
Acceptance:
- .kogen/intents/build-commits-after-an-agent-stages-files/acceptance.feature
- features/steps/build-commits-after-an-agent-stages-files__steps.js
- features/steps/build-commits-after-an-agent-stages-files__driver/witness_test.go.txt

A builder or reviewer that runs `git mv`, `git add` or `git rm` changes the Git index. Today such a Build can pass every check and review and then stop with `controller/internal_error: the staged index changed`. The moved-base paths and the review-only checkpoint check the index too and accept no staged change.

When a builder or reviewer round ends, however it ends, the staged entries of the index are those it had when the round started. The working files stay as the agent left them. A change of the index between rounds, which no agent made, is still refused as today. This covers native and external executors, with or without protected replacements.

Nothing is added to the command line or configuration, and no existing index check is removed.

## Decisions
- When a builder or reviewer round ends, however it ends, the staged entries of the index are those it had when the round started. The working files stay as the agent left them. (decision: D1, round 1) (evidence: build/builder.go; build/route.go; build/review_retry.go) (source: request)
- A change of the index between rounds, which no agent made, is still refused as today: the commit's index check, including its acceptance of staged entries equal to the reviewed tree, stays unchanged. (decision: D2, round 1) (evidence: build/commit.go; build/protected_transition.go) (source: request)
- A reviewer round is one run of the reviewer, a first, fresh or resumed review, until it returns, with its repairs and their verification; the automatic fresh review after an invalid verdict is its own round. (decision: D3, round 1) (evidence: build/route.go; build/review_retry.go; build/host.go) (source: request)
- In a staged plan the last stage's review and commit run inside the native builder's goal loop, so the builder's staged entries are restored before that review starts. (decision: D4, round 1) (evidence: build/goal.go; build/builder.go) (source: request)
- A commit made through this checkout during a round still stops the Build as head_moved and is not rebased over, while a destination commit that leaves this checkout's index alone is still replayed. Restoring the index alone would hide the caller's commit from the moved-base check, so the Build notes it before restoring. (decision: D5, round 1) (evidence: build/active_movedbase.go; build/active_movedbase_cli_test.go; features/steps/release-acceptance-passes-build__steps.js) (source: request)

## Source comparison
- addressed: need 1 is D1, D3 and D4; need 2 is D2.
- addressed: acceptance items 1 to 5 are scenarios of acceptance.feature: the builder and staged-plan scenarios, the reviewer repair, the user's staged change, the change staged by someone else, and the moved destination.
- addressed: `git mv`, `git add`, `git rm` and `controller/internal_error: the staged index changed` are preserved above; the existing `git rm` case of TestApprovedReplacementIsInPlaceBeforeTheBuilder keeps covering a staged removal.
- conflicting: the request lists no earlier tests or scenarios made false. No earlier Intent scenario changes, but two cases of the build package tests pin the replaced behaviour and are updated as listed under Tests.

## Tests
- A builder's staging is undone and the moved and edited file lands, also in a staged plan: the builder and staged-plan scenarios of acceptance.feature (scenario)
- A reviewer's staging is undone however its round ends: the reviewer repair and missing verdict scenarios of acceptance.feature (scenario)
- The user's staged change stays staged and the builder's does not: the rejected review scenario of acceptance.feature (scenario)
- A change staged by someone else after the last round still stops the Build: the foreign staging scenario of acceptance.feature (scenario)
- A Build without protected replacements whose builder stages a file lands on a moved destination: the moved destination scenario of acceptance.feature (scenario)
- A caller commit during a round still stops as head_moved: TestActiveMovedHeadWithCallerIndex in build/active_movedbase_cli_test.go (existing)
- Staged bytes that the candidate lacks no longer refuse the Build: update the case `builder stages bytes the candidate lacks` of TestApprovedReplacementIsInPlaceBeforeTheBuilder in build/history_test.go to expect a landed commit that holds the working file (regression)
- A reviewer's restaging no longer makes its invalid review ineligible: update the subtest `a restaged index is reported as the index, not as drift of contents` of TestKReviewVerdictStrandSafety in build/k_review_verdict_strand_test.go to expect an eligible review, the reviewer's file left in place and unstaged (regression)

## Proof size
No existing step drives a Build with the native builder and reviewer and then reads the Git index. The witness helper reuses the build package's test fixtures through a go overlay and writes nothing into the repository.

## Feasibility
- none
