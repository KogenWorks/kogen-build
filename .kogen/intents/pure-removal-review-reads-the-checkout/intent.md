# Review pure removals in the checkout

Slug: pure-removal-review-reads-the-checkout
Model: not applicable — the change removes a temporary mirror around a review and adds no state
Acceptance:
- .kogen/intents/pure-removal-review-reads-the-checkout/acceptance.feature
- features/steps/pure-removal-review-reads-the-checkout__steps.js
- features/steps/pure-removal-review-reads-the-checkout__driver/probe_test.go.txt

For a package with no `acceptance.feature`, Build runs Review in a temporary mirror whose entries are symlinks to the checkout. Every real file therefore resolves outside the review root: the reviewer's repair edits are refused as outside the checkout, and its findings on existing files as not being files of the repository. A defect that Review could repair stops the Build.

Review and resumed Review of such a package run with the checkout itself as the candidate root. The mirror is removed, together with the comment lines in `build/oneproofs.go` that describe it and the upstream change that is now made. Build takes the kogen-review version of the dependency, which reads a package without `acceptance.feature`; `go.mod` and `go.sum` change.

The Build adds the unit test `TestPureRemovalReviewReadsTheCheckout` to the `build` package. For a package with no `acceptance.feature`, it shows that the reviewer receives the checkout as its candidate root on review and on resume, that `review.MaterialOf` succeeds on that input, and that no `acceptance.feature` exists in the checkout afterwards. This command must succeed:

    go test ./build -run '^TestPureRemovalReviewReadsTheCheckout$' -v | grep -- '--- PASS: TestPureRemovalReviewReadsTheCheckout'

Unit tests stay green.

## Proof size
- The acceptance uses a Go driver, overlaid into package `build`, because no existing step runs a pure-removal Build with the independent review or sees the input the reviewer is given, and the named unit test does not exist before the Build.
- The driver uses the `reviewer` field of `delegate` in `build/host.go` and the existing test helpers of the `build` package, so keep their names and shapes.

## Decisions
- Review and resumed Review of a pure-removal package run with the checkout itself as the candidate root: the mirror is removed, that is isolateFeature, mirrorExcept and their calls in build/host.go, together with the comment lines in build/oneproofs.go that describe it and the kogen-review upstream change that is now made; the comment keeps what should still change in kogen-coordinator and kogen-verification (decision: D1, round 1) (evidence: build/host.go; build/oneproofs.go) (source: request)
- Still no file is written into the checkout to stand in for the feature; the mirror was decision D3 of the Intent build-checks-one-time-proofs, for as long as the consumed libraries needed the file, and that Intent is history and is not edited (decision: D2, round 1) (evidence: .kogen/intents/build-checks-one-time-proofs/intent.md; build/oneproofs.go) (source: request)
- Build takes the kogen-review version of the dependency that reads a package without acceptance.feature, v0.0.0-20261224214456-c8beb3c6816a of commit c8beb3c6816ac8efb38b69d2e52fcacfbd859f3a, so go.mod and go.sum change and no other module version does; the other review behaviour of the newer version arrives as the dependency provides it, with no Build code added for it (decision: D3, round 1) (evidence: go.mod; go.sum) (assumption: a scratch download gave this version for the commit and Build compiled against it unchanged apart from the removal) (source: request)
- Update exactly these, from what the tests then emit: build/testdata/reviewretry/approve.wire.json and build/testdata/reviewretry/changes.wire.json, rewritten by go test ./build -run '^TestKReviewRetryUnchangedValidRequests$' -update; the reviewer prompt hash of TestTheReviewerApprovesUnchangedCodeWithoutRepairs in build/review_test.go; and the last check of TestIntentFieldsMakeTheReviewersAuthority in consumes/kogen-review/native_test.go, replaced by a check that a review of an Intent without a feature in the checkout does not fail and that its authority states the Intent has no acceptance scenarios (decision: D4, round 1) (evidence: build/k_reviewretry_valid_test.go; build/review_test.go; consumes/kogen-review/native_test.go) (assumption: in a scratch copy with only the dependency raised, these three tests were the only failures of go test over the build, consumes, contract and cmd packages) (source: request)
- The Build adds the unit test TestPureRemovalReviewReadsTheCheckout to the build package: for a package with no acceptance.feature the reviewer receives the checkout as its candidate root on review and on resume, review.MaterialOf succeeds on that input, and no acceptance.feature exists in the checkout afterwards (decision: D5, round 1) (evidence: build/helper_test.go; build/host.go) (source: request)

## Source comparison
- Addressed: review and resumed Review use the checkout as candidate root; contract prose, D1, both scenarios.
- Addressed: repair edits and findings on existing files are accepted for a pure removal; both scenarios.
- Addressed: the mirror and its comment lines in `build/oneproofs.go` are removed; D1 and the one-time proof.
- Addressed: the newer kogen-review in `go.mod` and `go.sum`; D3, the step that makes review material.
- Addressed: no file is written into the checkout to stand in for the feature; D2, the step on `acceptance.feature` during and after review.
- Superseded: decision D3 of build-checks-one-time-proofs, the mirror; that Intent is not edited; D2.
- Addressed: the recorded values in `build/testdata/reviewretry/approve.wire.json`, `build/testdata/reviewretry/changes.wire.json`, `build/review_test.go` and `consumes/kogen-review/native_test.go`; D4.
- Addressed: the named test command; prose, D5. One-time proof; `## One-time proofs`.

## Tests
- Review and resumed Review of a package without acceptance.feature get the checkout as candidate root, their material is made and no feature file appears: add TestPureRemovalReviewReadsTheCheckout in the build package (integration)
- A pure removal whose review repairs an existing file, or blocks on it and is resumed, lands the repair: acceptance.feature (scenario)
- The reviewer's instructions and submit tool definition are those of the newer kogen-review: TestKReviewRetryUnchangedValidRequests with its goldens rewritten (existing)
- The reviewer prompt is that of the newer kogen-review: TestTheReviewerApprovesUnchangedCodeWithoutRepairs with its new hash (existing)
- A review of an Intent without a feature does not fail and states it has no acceptance scenarios: TestIntentFieldsMakeTheReviewersAuthority with its last check replaced (existing)

## One-time proofs
- the review mirror is gone: `! grep -rqE 'isolateFeature|mirrorExcept' build`

## Feasibility
- none
