# Fix private information guard false positives

Slug: fix-private-info-guard-false-positive-and-timing
Model: not applicable — a line classifier and one added verification check, with no meaningful state
Acceptance:
- .kogen/intents/fix-private-info-guard-false-positive-and-timing/acceptance.feature
- features/steps/fix-private-info-guard-false-positive-and-timing__steps.js
- features/steps/fix-private-info-guard-false-positive-and-timing__driver/guard_test.go.txt

In `KogenWorks/kogen-build`, `checkPrivateInfo` runs only inside `commitApproved` (`build/commit.go:79`), after checks and review have passed. Its generic credential assignment pattern (`build/private_info.go:48`) flags any quoted value of 6 or more non-whitespace characters assigned to `password`, `passwd`, `secret`, `api_key`, `access_token`, `auth_token` or `client_secret`, also clearly synthetic ones in test and step files. Studio Build `7226b7a0` passed check and review twice and then failed commit on `features/steps/studio-unpause-team-seat-provisioning__steps.js:17`; Lab task `fulfillment-stripe-webhook-1` also stopped with `candidate/private_information` at commit.

Outcome: in `build/private_info.go`, clearly synthetic placeholders in test, step and fixture files no longer count as secrets, and real `private_information` findings are reported as `file:line: kind` for repair during candidate verification, before review. The commit gate stays. Nothing else about the guard changes (personal paths, private network addresses, private words).

The Build that delivers this change is guarded by the current rule, without the exemption: no added line may hold a whole credential-like literal. In tests, compose such lines by concatenation.

## Decisions
- All real key, token, PEM, bearer and URL-credential patterns stay active in every file; only the generic assignment pattern of secretPatterns exempts a quoted value that contains synthetic, placeholder, dummy, example or fake, case-insensitive, and only in a test, step or fixture path. (decision: D1, round 1) (constraint: Every generic assignment on a line is judged by its own quoted value, so one synthetic value never exempts another value on the same line.) (evidence: build/private_info.go) (source: request)
- A test, step or fixture path is a file under a features/steps/, testdata/ or fixtures/ directory at any depth, or a file whose name contains _test., .test. or .spec.; file names and the commit message get no exemption. (decision: D2, round 1) (evidence: build/private_info.go; build/private_info_test.go) (source: request)
- Candidate verification runs the private information check before review and reports a finding in an editable candidate file or file name as a failed check with file:line: kind, which goes back to the builder or reviewer for repair like the other guard checks. (decision: D3, round 1) (constraint: The failed check is a guard check like added silencing, not a configured project check or a baseline failure.) (constraint: The check output never holds the matched value, private word or private file name.) (evidence: build/build.go; build/comments.go; build/silencing.go; build/route.go) (source: request)
- A finding the repair owner cannot edit (commit message, protected baseline file) or an unreadable private words file stops the Build before review with the existing candidate/private_information refusal listing every finding. (decision: D4, round 1) (evidence: build/private_info.go; build/private_info_test.go; build/build.go) (source: request)
- Keep the existing checkPrivateInfo call in build/commit.go:79 as the final commit gate. (decision: D5, round 1) (evidence: build/commit.go) (source: request)

## Source comparison
- addressed: exemption for `synthetic`, `placeholder`, `dummy`, `example`, `fake` under `features/steps/`, `testdata/`, `fixtures/` or names with `_test.`, `.test.`, `.spec.`; source Change 1; contract D1, D2 and acceptance.feature.
- addressed: real token prefixes such as `ghp_` or `sk_live_` still fail in test and step files; source Change 1 and 3; contract D1 and acceptance.feature.
- addressed: check during verification before review, `file:line: kind`, commit gate kept; source Change 2; contract D3, D4, D5.
- addressed: tests in `build/private_info_test.go`; source Change 3; contract Tests.

## Tests
- A synthetic password literal in a test or step file passes, for each marker word and test path form: add cases to `build/private_info_test.go` (unit)
- A synthetic password literal in non-test source still fails, as does a non-synthetic value in a test file, also beside a synthetic one on the same line: add cases to `build/private_info_test.go` (unit)
- A real-looking token prefix (`ghp_`, `sk_live_`) in a test or step file still fails, also when it holds a marker word: add cases to `build/private_info_test.go` (unit)
- A `private_information` finding is reported before review starts: add a test with a counting reviewer to `build/private_info_test.go` (integration)
- An editable finding goes back for repair instead of ending the Build at commit: update `TestBuildRefusesPrivateKeyInSourceFile` and `TestBuildRefusesPrivateWordWithoutLeakingIt`, keeping their no-leak and unchanged-HEAD assertions (integration)
- Unrepairable findings and an unreadable words file still refuse the Build: `TestBuildRefusesPersonalPathInTestAndPrivateIPInIntent`, `TestBuildRefusesPrivateWordInCommitMessage` and `TestBuildRefusesWhenPrivateWordsFileCannotBeRead` (existing)

## Proof size
The behaviour is visible only in a Build with a scripted builder and a counting reviewer. No existing step offers that, so one small driver test is overlaid onto the `build` package with `go test -overlay` and uses the package's existing fixture helpers.

## Feasibility
- none
