# Pursue goal recovery in external Build rounds

Slug: external-build-goal-recovery
Model: .kogen/intents/external-build-goal-recovery/model.qnt invariants=NoSuccessWhileRed,BoundedConversations,NoReviewWhileRed seed=1 samples=200 steps=20
Acceptance:
- .kogen/intents/external-build-goal-recovery/acceptance.feature
- features/steps/external-build-goal-recovery__steps.js
- features/steps/external-build-goal-recovery__driver/run.js
- features/steps/external-build-goal-recovery__driver/fixture.go.txt

Close the goal-checking and bounded no-progress recovery gaps on the external Build execution path (`build/executor_external.go`, `build/builder.go`, `build/noprogress.go`, `build/route.go`, `build/build.go`) so external Build routes pursue their goal like the native `goalLoop` path without duplicating the separately held `kogen-loop` one-path migration.

After each external builder round, preserve the complete unmet verification results in the feedback sent back to the executor, including when an unchanged round skips redundant re-verification of an already-red tree (replacing the previous single-failure-only truncation on unchanged external rounds). Never report success, advance a stage, or proceed to independent Review while any configured check, setup command, acceptance scenario, model check, or worktree cleanliness requirement remains red (`goalFailures(pass)` non-empty).

When unchanged inaction persists across external rounds on a red tree, close the stalled external session and open one fresh recovery conversation (subject to the executor's `MaxRounds` cap) carrying the original Build context, the diff so far, and the complete unmet verification results. If the recovery conversation repairs the candidate, run independent final verification and independent Review before landing a single commit with usage summed across both conversations. If unchanged inaction persists in the recovery conversation, stop without success (`candidate/no_progress`), leaving edits in place with no commit, no Review, and no third conversation.

Preserve external executor custody checks (protected baseline and HEAD guards), interruption handling (`SIGTERM`/`SIGINT` exit codes and `StageTool` checkpoint), exact approval bytes, configured checks, independent final verification and Review, and the existing native `goalLoop` path. Update the two external no-edit tests in `build/k19_no_progress_test.go` whose expectations asserted the old single-conversation truncation and immediate round-3 stop.

## Decisions
- Every Build route pursues its goal, including external executors: after an external round, preserve the complete unmet verification results as feedback (including on unchanged red rounds instead of truncating to only the first failure) and never report success or proceed to Review while any check, setup, acceptance scenario, model, or worktree cleanliness gate remains red. (decision: D1, round 1) (constraint: do not relax configured checks) (constraint: do not count claims as landings) (evidence: build/executor_external.go; build/builder.go; build/noprogress.go; build/goal.go; build/route.go) (source: request)
- When unchanged inaction persists across external Build rounds on a red tree, close the stalled session and allow one fresh recovery conversation carrying the original context, diff so far and complete unmet verification results, then stop without success (candidate/no_progress) if unchanged inaction persists in the recovery conversation. (decision: D2, round 1) (constraint: at most one fresh recovery conversation) (constraint: no third conversation on continued inaction) (constraint: respect executor MaxRounds cap) (evidence: build/builder.go; build/noprogress.go; build/executor_external.go; build/build.go; build/k19_no_progress_test.go) (source: request)
- Preserve external executor custody, interruption handling, independent final verification and Review, protected files, exact approval, and usage accounting summed across both conversations; keep the native goalLoop path untouched and do not duplicate the separately held kogen-loop one-path migration. (decision: D3, round 1) (constraint: do not duplicate kogen-loop one-path migration) (constraint: preserve protected files and exact approval) (constraint: sum usage across conversations) (evidence: build/executor_external.go; build/executor_test.go; build/context_external_test.go; build/goal.go; go.mod) (source: request)

## Source comparison
- addressed: complete unmet verification feedback after external rounds (including unchanged red rounds) and never reporting success while checks remain red — `intent.md` D1, `acceptance.feature` scenarios 1 and 2, `model.qnt` `NoSuccessWhileRed`.
- addressed: one fresh recovery conversation with original context, diff so far and unmet checks on persistent unchanged inaction, then bounded stop without success if inaction persists — `intent.md` D2, `acceptance.feature` scenarios 1 and 2, `model.qnt` `BoundedConversations`.
- addressed: external executor custody, interruption, independent final verification and Review, protected files, exact approval, usage accounting, and passing control tested via actual external execution (`claudecode` + `clauderuntime`) — `intent.md` D3, `acceptance.feature` scenarios 1 through 5, `model.qnt` `NoReviewWhileRed`.
- omitted by request: the separately held `kogen-loop` one-path migration (`go.mod` and `build/executor_native.go` remain unchanged).

## Tests
- Unchanged red external rounds preserve the complete unmet verification results in feedback and recover to green via one fresh recovery conversation with summed usage, independent final verification and Review: add actual external execution test in `build/` and scenario 1 of `acceptance.feature` (integration)
- Persistent unchanged inaction in the fresh recovery conversation stops without success as `candidate/no_progress` with no third conversation, edits preserved and summed usage: update `TestExternalRoundsWithoutEditsGetANoticeThenStopAsNoProgress` and `TestAnInvalidExternalBlockerClaimWithoutEditsGetsTheNoteThenTheNotice` in `build/k19_no_progress_test.go` and scenario 2 of `acceptance.feature` (regression)
- Interrupted external round (including during recovery) stops with the signal exit code, `StageTool` checkpoint, preserved edits and no review or commit: add external recovery interrupt test in `build/` and scenario 3 of `acceptance.feature` (integration)
- Passing external control lands in one conversation with accurate usage accounting, independent final verification and Review: scenario 4 of `acceptance.feature` and existing `TestExternalTaskAndRunRecords` in `build/executor_test.go` (existing)
- Protected file mutation during an external recovery round stops with `candidate/baseline_changed` and leaves HEAD and approval intact: scenario 5 of `acceptance.feature` and existing `TestExternalProtectedMutationStopsWithBaselineChanged` in `build/executor_test.go` (existing)
- Goal check rejects any pass with failed checks, failed setup, not-run checks, or unclean/moved tree so success is never reported while checks remain red: existing `TestGoalRequiresEveryCheckGreen` in `build/goal_test.go` and `steps.Verify`/`stageGate` guard (unit)

## Feasibility
- none
