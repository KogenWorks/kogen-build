# Remove the unused Build baseline cache

Slug: remove-unused-baseline-cache
Model: not applicable — removing unreachable code changes no live state transitions
Acceptance:
- .kogen/intents/remove-unused-baseline-cache/acceptance.feature
- features/steps/remove-unused-baseline-cache__steps.js

Remove the unused per-base cache, its obsolete tests and synthetic fixtures, including stale current documentation. Do not revive it, leave stubs or change runtime policy. Keep normal Build, approval, resume, receipt custody and configured checks intact. No changes to historical evidence or existing user data.

## Decisions
- Establish no non-test consumer before removing: at 606ac55628888486820cc89062ae2fd80e8b6287 the repository Go reference audit found baselineIdentity, baselineCachePath, baselineEvidence, readBaselineEvidence and publishBaselineEvidence only in build/baseline_cache.go and build/baseline_cache_test.go. Remove that implementation, TestBaselineCacheTreeAndCustody and TestBaselinePerBaseIdentity with their fixtures and the stale kogen-baselines comment. (evidence: build/baseline_cache.go; build/baseline_cache_test.go; build/reuse_shadow.go) (source: request)
- Ensure no orphaned cache-specific feature steps or references remain. Preserve immutable historical evidence paired to its original Intent, not as current coverage. The historical bindings for k-build-baseline-umask, build-use-ordinary-baseline-fixtures and relink-baseline-identity-test-fixture belong to their original features; the two existing-tests.txt inventories belong to k-review-seam and k-state-goldens. Do not edit them or depend on them for this Intent. (evidence: build/history.go; .kogen/intents/k-build-baseline-umask/acceptance.feature; .kogen/intents/relink-baseline-identity-test-fixture/acceptance.feature; .kogen/intents/build-use-ordinary-baseline-fixtures/acceptance.feature; .kogen/intents/k-review-seam/intent.md; .kogen/intents/k-state-goldens/intent.md) (source: request)
- Normal Build and resume execute configured baseline checks and retain their receipts under existing reuse rules. Keep the original ordered baseline with names, commands, statuses and outputs across resume; resumed verification runs due checks on the candidate, not a replacement original baseline. Keep valid receipt and ledger reuse, final green and review requirements, approval and custody refusals. Preserve the four live tests in the mixed test file even if relocated. (evidence: build/baseline.go; build/baseline_cache_test.go; build/failing_check_test.go) (source: request)

## Source comparison
- Addressed: the queued problem in “Queue all the problems to be fixed” is this one removal. Decisions and the retirement scenario cover the cited revision, unused implementation, tests, fixtures and references. The retirement scenario requires absence of writeBaselineEvidence and all other baselineEvidence writers, including the publication helper. No replacement writer.
- Addressed: preservation and passing Build and consumer suites are covered by Tests and the configured go-test gate. Historical evidence is not current product surface under the supplied simplicity rule. The old steps remain attached to their own historical scenarios, not reusable tests of the new tree. No other requested work omitted or superseded.

## Tests
- Remove dead implementation, obsolete tests, fixtures and unowned references: Retire only the unused cache (scenario)
- Preserve repeat receipt hits, failure execution, comparison output and independent repository custody: TestBaselinePerBaseEligibility, TestBaselinePerBaseFailures, TestBaselineComparisonPassingOutput and TestBaselinePerBaseCustody (existing)
- Real Build and resume retain ordered baseline evidence and run required verification: TestFailingCheckBuildEvidence and TestCheckLedgerIsSavedAndReusedAfterResume (existing)
- Approval and staged custody remain enforced: TestResumeOfAFailedCommitIsRefusedAfterAnEditOrAMovedHeadOrAChangedApproval and TestAResumeStillRefusesEveryChangeToWhatIsStaged (existing)
- Build and consumer suites pass: configured go-test, GOFLAGS=-trimpath go test ./... (existing)

## Feasibility
- Repository symbol and receipt inventory located mixed live and obsolete coverage (probe 1: exit 0, 0.0 s).
- Identified saved baseline checks and historical fixture references (probe 2: exit 0, 0.1 s).
- Verified tracked historical ownership (probe 3: exit 0, 0.0 s).
- No other Go references found; shell brace glob for features failed, resolved with explicit paths next (probe 4: exit 0, 0.1 s).
- Confirmed original feature sentences and current reference locations (probe 5: exit 0, 0.1 s).
- Prepared implementation controls, recorded historical file digests and prepared the snapshot check (probes 6–8: exit 0, 0.0 s each).
