# Align inspect with external review refusals

Slug: inspect-agrees-with-resume
Model: not applicable — this change reuses the existing externalReviewRefusal predicate for facts publication and checkpoint refusal readback without adding new persisted Build states or transitions.
Acceptance:
- .kogen/intents/inspect-agrees-with-resume/acceptance.feature
- features/steps/inspect-agrees-with-resume__steps.js
- features/steps/inspect-agrees-with-resume__driver/witness_test.go.txt

When a Build stops at a review stage of an external reviewer (resume capability: none) in a state that `externalReviewRefusal` in `build/review_retry.go` refuses — the review ended with a blocking finding that only that reviewer's own new decision can clear, the checkpoint records no complete green pass the review started from, or the saved review state cannot be read — inspect facts and checkpoint refusal readback must agree with `resume`. For example, when Build `94eec4ef` ended `review 1: changes, 1 blocking` and `failed ...: review_blocked`, inspect reported `resume_status` `potentially_available`, while resume answered `candidate/resume_refused: Build 94eec4ef: review 1 by executor antigravity ended with a blocking finding that only that reviewer's own new decision can clear, and its session cannot be resumed (resume capability: none)`.

In this repository (`kogen-build`), inspect reads the published local facts (`.kogen/local/facts/<run>.json`, `catalog.json`, `completion.json`) and calls `build.CheckpointBuilderRefusal(path)` to read checkpoint-level refusal reasons without opening a Build. Previously, `localFacts.update` checked only `builderResumeRefusal()` and left such stopped external-review Builds with `resume_status` `potentially_available` and listed in `completion.json`'s `resume` array, while `CheckpointBuilderRefusal` ignored `externalReviewRefusal()` and errored when `Executor` was nil (native builder with external reviewer).

`localFacts.update` and `CheckpointBuilderRefusal` must take their external-review refusal decision from `externalReviewRefusal()` so inspect and resume cannot disagree:
- On a stopped Build refused by `externalReviewRefusal()`, `localFacts.update` publishes `resume_status` `unsupported` in `facts/<run>.json` and `catalog.json`, omits the Build from `completion.json`'s `resume` list (keeping it in `inspect`), and preserves the review's blocking findings in `blockers`.
- `CheckpointBuilderRefusal(path)` decodes the checkpoint `State`, populates the Intent model via `stateIntent` when at an external review stage, and returns the exact refusal string from `builderResumeRefusal()` or `externalReviewRefusal()` (for both native-builder and external-builder checkpoints), or an empty string when neither refuses.
- `externalReviewStage()` guards against a nil `Config`.
- Resume behavior is unchanged in every case. A stopped external review stage with a complete green pass and no blocking verdict continues to be reported as `potentially_available`, listed in `completion.json`'s `resume` list, and returns an empty refusal from `CheckpointBuilderRefusal`.
- Do not add new options, new `resume_status` values, or comments.

## Proof size
- `features/steps/inspect-agrees-with-resume__driver/witness_test.go.txt` is used because observing `build.Build`, `build.Resume`, `.kogen/local/facts/<run>.json`, `catalog.json`, `completion.json`, and `build.CheckpointBuilderRefusal` on external-reviewer Builds with a scripted executor and temporary Git repository requires a Go `-overlay` witness in `package build` reusing `newEnv`, `newLineupExec`, and `withLineup`; no existing Cucumber step in this repository exercises `build.CheckpointBuilderRefusal` or external-review facts publication.

## Decisions
- Set resume_status to unsupported in build/facts.go localFacts.update whenever a stopped Build is refused by externalReviewRefusal, using the same refusal check as resume so facts/<run>.json, catalog.json and completion.json agree with resume without adding any new status or option (decision: D1, round 1) (evidence: build/facts.go; build/review_retry.go; build/resume.go) (source: request)
- Evaluate both builderResumeRefusal and externalReviewRefusal in build.CheckpointBuilderRefusal using the decoded checkpoint State and stateIntent model so Inspect receives the exact refusal reason resume would return for blocking findings, missing complete green base, or unreadable saved review state across both native-builder and external-builder checkpoints (decision: D2, round 1) (evidence: build/facts.go; build/review_retry.go; build/resume.go; build/state.go; build/core_state.go) (source: request)
- Keep resume behavior unchanged in every case and keep stopped external review stages that have a complete green pass and no blocking verdict reported as potentially_available with an empty checkpoint refusal (decision: D3, round 1) (evidence: build/facts.go; build/review_retry.go; build/resume.go) (source: request)

## Source comparison
- Addressed: stopped external-review Build refused for a blocking finding reports `resume_status` `unsupported`, is excluded from `completion.json` resume candidates, and `CheckpointBuilderRefusal` returns the exact reason `resume` refuses with (`candidate/resume_refused`); source Request Problem, Evidence, Need 1, Need 2, Acceptance 1; contract prose, D1, D2, Scenario "Blocked external review is reported as unsupported with the resume refusal reason". Note: the `kogen intent inspect` CLI formatting itself lives in the `kogen` repository and consumes these facts and `CheckpointBuilderRefusal`.
- Addressed: stopped external-review checkpoints without a complete green pass or with unreadable saved review state return the exact refusal reason `resume` gives; source Request Problem, Need 1, Need 2; contract prose, D2, Scenario "External review without a complete green pass or with unreadable state matches resume refusal".
- Addressed: stopped external-review Build with a complete green pass and no blocking verdict stays `potentially_available` in facts, remains in `completion.json` resume candidates, returns an empty checkpoint refusal, and resumes unchanged; source Request Keep unchanged, Acceptance 2; contract prose, D3, Scenario "Resumable external review with a complete green pass stays potentially_available".
- Addressed: no new options, no new statuses beyond existing inspect statuses, no comments; source Request Not wanted; contract prose, D1.

## Tests
- Stopped external review with blocking finding publishes unsupported resume_status, excludes Build from completion resume list, and CheckpointBuilderRefusal matches resume refusal: integration test in build and acceptance scenario (scenario)
- External review checkpoints with missing complete green pass or unreadable saved review state return the exact externalReviewRefusal reason matching resume: integration test in build and acceptance scenario (regression)
- Stopped external review with complete green pass and no blocking verdict stays potentially_available, returns empty checkpoint refusal, and resumes cleanly: integration test in build and acceptance scenario (regression)

## Feasibility
- none
