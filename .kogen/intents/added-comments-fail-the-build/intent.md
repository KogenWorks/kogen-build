# Fail a Build that adds unrequested comments

Slug: added-comments-fail-the-build
Model: not applicable — this change adds a stateless diff check, prompt notice, and blocker classification without multi-step state transitions
Acceptance:
- .kogen/intents/added-comments-fail-the-build/acceptance.feature
- features/steps/added-comments-fail-the-build__steps.js
- features/steps/added-comments-fail-the-build__driver/main.go

Apply the proven fix from commit `2a7b208f78ade9a41465c5b83e929e93c3d29442` on branch `lab/no-comments` by running `git fetch origin lab/no-comments` and applying `git diff --binary 2a7b208f78ade9a41465c5b83e929e93c3d29442^ 2a7b208f78ade9a41465c5b83e929e93c3d29442`. Write no other product code or test. If the diff no longer applies cleanly, apply the same diff with `git apply --3way`, resolve only the conflicting lines so that both main's change and this one are kept, and change nothing more. If `go.mod` or `go.sum` conflicts, keep main's `kogen-coordinator` requirement if it is newer and run `GOPRIVATE='github.com/KogenAI/*' go mod tidy`. If a golden file under `build/testdata` (such as `build/testdata/context-external-golden.json`) conflicts, take main's copy of it, then run `npm ci --prefix testdata/tools/cucumber` and `go test ./build -run '^(TestContextExternalNativeBytes|TestOpeningMessageEqualsTheElixirReference|TestNamedFeedbackCompatibility)$' -update` instead of merging it by hand, changing nothing else in those golden files.

After the diff is applied:
- The builder's opening message instructs the builder to write no code comments in source or tests unless the approved Intent asks for one, to keep existing comments, and that Kogen refuses a candidate that adds comment lines.
- A candidate that adds comment lines over the Build's start commit fails the `added-comments` check and goes back to the builder, while comment lines already in the start commit are not reported.
- The `added-comments` output names each added line as `path:line` and text, caps the listed lines at 40 followed by a remaining-count line (such as `... and 10 more` for 50 added lines), tells the builder to delete them, and says that if the approved Intent asks for them the builder reports a blocker naming `.kogen/intents/<slug>/intent.md` with one line `This change adds comments in <path>: <reason>.` per file as the reason.
- That permission line in the approved Intent lets the comments of that file through, and the Build lands with them.
- While `added-comments` is failing, a blocker naming that `intent.md` whose reason contains such a line for a flagged file stops the Build as `request/needs_rewrite`, marked `BUILDER-REPORTED` and naming the line, with edits left in place; a line for an unflagged file, or no such line, stops as `candidate/build_blocked`.
- An added comment whose text reads like a host failure (such as `out of memory`) goes back to the builder like any other added comment, even across two failing passes, without stopping for the host, and the Build lands once the comment is removed.

After applying the diff, `go test -count=1 -v ./build -run 'AddedComments'` runs four tests and passes, and `sh spec/check.sh` and the existing `go-test` suite keep passing. The `controls.json` reference patches were extracted with `git diff`.

## Decisions
- Apply commit 2a7b208f78ade9a41465c5b83e929e93c3d29442 from lab/no-comments with git fetch origin lab/no-comments and git diff --binary 2a7b208f78ade9a41465c5b83e929e93c3d29442^ 2a7b208f78ade9a41465c5b83e929e93c3d29442 without writing other product code or tests, using git apply --3way on conflicts and keeping newer kogen-coordinator in go.mod and go.sum with GOPRIVATE='github.com/KogenAI/*' go mod tidy (decision: D1, round 1) (constraint: Apply only the diff from commit 2a7b208f78ade9a41465c5b83e929e93c3d29442 and write no other product code or tests) (evidence: go.mod; build/build.go; build/builder.go; build/prompt_text.go; build/silencing.go; build/envfailure.go; build/goal.go) (source: request)
- Regenerate any conflicting golden files under build/testdata including build/testdata/context-external-golden.json from main's copy with npm ci --prefix testdata/tools/cucumber and go test ./build -run '^(TestContextExternalNativeBytes|TestOpeningMessageEqualsTheElixirReference|TestNamedFeedbackCompatibility)$' -update (decision: D2, round 1) (constraint: Never merge golden files under build/testdata by hand; change nothing else in regenerated golden files) (evidence: build/build.go; build/builder.go; build/prompt_text.go) (source: request)
- Verify the applied diff with go test -count=1 -v ./build -run 'AddedComments', sh spec/check.sh, and the existing go-test check, while acceptance observes the behavior through a scripted-model Go driver without naming the diff's tests or reading golden files (decision: D3, round 1) (constraint: Acceptance runs a Build over a temporary repository with a scripted model and does not name the diff's own tests or read golden files) (evidence: build/hooks.go; build/helper_test.go; build/helper_report_test.go; spec/check.sh) (source: request)

## Proof size
A hand-written Go driver (`features/steps/added-comments-fail-the-build__driver/main.go`) is required because no existing step file or fixture in the repository invokes `build.Build` over a temporary repository with a scripted model provider to observe the opening message, `added-comments` feedback, permission-line landing, blocker classification, and host-failure exemption end to end. Six focused scenarios cover all requested behaviors and each fails on main at a `Then` assertion.

## Source comparison
- addressed: apply commit `2a7b208f78ade9a41465c5b83e929e93c3d29442` from `lab/no-comments` via `git fetch origin lab/no-comments`, `git diff --binary 2a7b208f78ade9a41465c5b83e929e93c3d29442^ 2a7b208f78ade9a41465c5b83e929e93c3d29442`, `git apply --3way`, `go.mod`/`go.sum` `kogen-coordinator` conflict rule with `GOPRIVATE='github.com/KogenAI/*' go mod tidy`, and golden regeneration with `npm ci --prefix testdata/tools/cucumber` and `go test ./build -run '^(TestContextExternalNativeBytes|TestOpeningMessageEqualsTheElixirReference|TestNamedFeedbackCompatibility)$' -update`; source Need; contract prose and D1–D2.
- addressed: builder opening message no-comments rule, `added-comments` check excluding start-commit comments, 40-line cap with `... and 10 more`, delete guidance, `.kogen/intents/<slug>/intent.md` and `This change adds comments in <path>: <reason>.` permission line, `request/needs_rewrite` with `BUILDER-REPORTED` vs `candidate/build_blocked`, and `out of memory` host-failure exemption across two passes; source Behaviour after the diff; contract prose, `acceptance.feature`, and `features/steps/added-comments-fail-the-build__steps.js`.
- addressed: scripted-model temporary-repository acceptance driver, no naming of diff tests or golden reads in acceptance, deferred `controls.json` with eight `git diff` patches and `build/testdata/context-external-golden.json` reference, plus Build verification with `go test -count=1 -v ./build -run 'AddedComments'`, `sh spec/check.sh`, and `go-test`; source Acceptance and Checks; contract prose, D3, `## Tests`, and `controls.json`.

## Tests
- opening message states the no-comments rule, keeping existing comments, and candidate refusal on added comments: acceptance scenario observing the opening message and existing golden tests in go-test (scenario)
- added comment lines fail the added-comments check with capped path:line entries, remaining count, delete instruction, and blocker guidance while start-commit comments are ignored: acceptance scenario and diff tests run by go test -count=1 -v ./build -run 'AddedComments' (integration)
- approved Intent permission line lets comments in that file through so the Build lands with them: acceptance scenario and diff tests run by go test -count=1 -v ./build -run 'AddedComments' (integration)
- blocker naming intent.md during a failing added-comments pass stops as request/needs_rewrite for a flagged file and candidate/build_blocked for an unflagged file or missing permission line: acceptance scenarios and diff tests run by go test -count=1 -v ./build -run 'AddedComments' (integration)
- added comment containing host-failure wording goes back to the builder across two failing passes without a host stop and lands once removed: acceptance scenario and diff tests run by go test -count=1 -v ./build -run 'AddedComments' (integration)
- existing repository behavior and spec suite remain green after applying the diff: existing go-test and sh spec/check.sh checks (existing)

## Feasibility
- none
