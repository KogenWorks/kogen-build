# Honor exact approved history replacements

Slug: build-exact-approved-history-replacements
Model: not applicable — one per-file decision on existing immutable tree and approval inputs; no new state transitions
Acceptance:
- .kogen/intents/build-exact-approved-history-replacements/acceptance.feature
- features/steps/build-exact-approved-history-replacements__run.js
- features/steps/build-exact-approved-history-replacements__driver/_history_test.go

Remove the history veto only for an authenticated current exact replacement. Apply this at every history evaluation, including verification and landing. Use the existing Build and Coordinator authority, not a new approval format or a trust decision based on a path or proposal alone. Do not change approvals or publish a release.

## Decisions
- An approved exact replacement must pass the history check. Require the exact canonical listed historical path, approved original bytes at the start and the approved after bytes in the candidate tree, with current base, approval, original baseline and SHA-256-bound proposal validated through existing adapters. Preserve regular-file identity and mode guards. (evidence: build/history.go; build/protected_transition.go) (source: request)
- The candidate must still fail for unlisted historical edits or deletions, changed before or after bytes, stale base or approval, missing or substituted proposal, path aliases, and unrelated protected changes. Evaluate other paths independently. Preserve approved whole-file deletions and existing refusal behavior when no applicable exact replacement is approved. Retirement alone never permits edits; replacement alone never permits deletion. (evidence: build/history.go; build/history_test.go) (source: request)
- Do not introduce a general historical-file bypass, weaken checks, alter approvals or publish a release. Preserve normal validation, verification, independent Review and signing gates. Only the exact verified and reviewed candidate may land, including on commit resume. (evidence: build/build.go; build/commit.go; build/commit_failed_resume_test.go) (source: request)

## Source comparison
- Addressed: request's TestExactHistoryProbe (Build a70bf6c3, Coordinator d1834628, Loop fb2d2ad6; factory-work-by-problem revision 242, EU2 factory-manager/work/wake0637/probe_test.go and probelog) maps to acceptance.feature exact and Decisions 1–3. The c1940205 work did not fix the guard retained at 85aae2d1. The 17 December Context 6ad4bb04 and 46e37b4f, Canon 1bad29e3 and Doctor 913f525b stops do not prove exact approval. Reproduce the authenticated case locally, not those jobs.
- Addressed: refusal classes, retained mixed historical coverage, whole-file retirement and final bytes map to the remaining feature rows and Tests; gate and no-release constraints to Decisions 2–3. No omitted, conflicting or superseded request requirements.

## Tests
- Authenticated exact historical replacement through commit including retained scenarios: add TestExactHistoryReplacement in build/history_test.go covering the reported regression (regression)
- Mixed edits and deletions, authorized retirement alongside replacement, and all refusal classes in Decisions 1–2: cover with TestListedHistory via the supplied Go overlay and maintain focused Build adapter coverage for start and final tree byte drift (integration)
- No applicable approval and independent retirement controls: TestHistoryEditInAnotherIntentFolderIsRefusedBeforeChecks, TestHistoryEditOfAnotherIntentsStepDriverIsRefusedBeforeReplay, TestHistoryDeletionIsRefusedBeforeChecks and TestMixedRetirementRejectsEveryUnrelatedChange (existing)
- Protected signing failure and commit resume custody: TestMarkedCommitResumeKeepsTheVerifiedProtectedTree (existing)

## Feasibility
- Go 1.27.2, module dependencies, Git, shell and Node 24 with configured Cucumber. The step uses go test -overlay with TestListedHistory subtests in ./build, requiring actual PASS lines and successful completion. Temporary Git fixtures use historyCandidateEnv, project.ReadApproval/WriteApproval and Intent.ProtectedDiff (raw JSON bytes or error; array of path and base64 before/after), then e.reviewed with scripted local provider and Input.Outcome. Check exit 0 with review requests, checks and HEAD tree matching Outcome.Tree plus exact Git blob, or exit 1 without review or commit; unlisted mixed changes retain candidate/history_changed naming the offending material. No external assets or job files.
- Module inventory via go list -m did not locate the dependency directory (exit 1, 0.3 s); direct package lookup and existing deletion control succeeded (exit 0, 47.8 s). Coordinator and fixture inspection confirmed proposal and approval interfaces (exit 0, 0.6 s, 0.7 s and 0.1 s).
- Focused overlay reproduced history_changed after successful ProtectedDiff and exercised the README landing and deliberate blob mismatch (diagnostic pipeline exit 0, 71.2 s). Focused scratch control confirmed mixed, retirement and selected refusals via Go subtest PASS lines (diagnostic pipeline exit 0, 43.7 s). Formatting and control generation succeeded (exit 0, 0.1 s each).
- evidence: {"id":"landing","kind":"observer","inputs":["build/history_test.go","build/helper_test.go","build/review_test.go"],"observers":["features/steps/build-exact-approved-history-replacements__run.js","features/steps/build-exact-approved-history-replacements__driver/_history_test.go"],"checks":[{"name":"good","command":"node features/steps/build-exact-approved-history-replacements__run.js good","exit":0,"output":""},{"name":"bad","command":"node features/steps/build-exact-approved-history-replacements__run.js bad","exit":1,"output":"rejected wrong blob\n"}]}
