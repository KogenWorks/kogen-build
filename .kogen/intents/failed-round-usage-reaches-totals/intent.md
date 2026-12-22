# Count the usage of failed agent rounds

Slug: failed-round-usage-reaches-totals
Model: not applicable — a correction of how one running total is started and added to; no new state, stage or transition
Acceptance:
- .kogen/intents/failed-round-usage-reaches-totals/acceptance.feature
- features/steps/failed-round-usage-reaches-totals__steps.js
- features/steps/failed-round-usage-reaches-totals__driver/fixture_test.go.txt

A Build whose first agent round fails reports that the agent used zero tokens at no cost and calls that `complete`, so "used nothing" cannot be told from "not counted" and the spend records are too low. `startBuilder` (build/executor_external.go) starts the totals of the Build's own external executor (`Attempt.Executor`) at a complete zero, and `drive` (build/builder.go) returns on a round's error before `recordExecutor`, the one place that adds usage, so usage that came back with the error is dropped. That includes a finished round stopped by the protected-file check, whose result `runGuardedRound` returns together with a `baseline_changed` error.

Afterwards, for `Attempt.Executor` only:

1. Until a round has finished or has reported usage, the totals are unknown: in `result.json`, `executor.usage` has null `input`, `cached`, `output` and `reasoning`, `state` `unknown` and no `cost_usd`. The summary line then reads `executor: claude-code (harness-reported tokens input=unknown cached=unknown output=unknown reasoning=unknown, estimate unknown)`; `executorUsageLine` already prints `input=unknown cached=unknown output=unknown reasoning=unknown, estimate unknown` for null counts.
2. The first usage that is counted becomes the total. It is not added to an unknown total, which would stay unknown.
3. A round that returns an error together with a non-empty usage has that usage counted once, by the same summing rule as a finished round. This covers a round that failed (`executor/failed`, `executor/usage_limit` and the others) and a round stopped by the protected-file check (`candidate/baseline_changed`) or the HEAD check (`candidate/head_moved`).
4. A round that returns an error without usage leaves the totals as they were.
5. `executor.rounds` still counts only rounds that ended without an error, so the round limit does not change.

Unchanged: the summing rule itself (`ExecutorUsage.Plus` in kogen-executor), totals of Builds in which every round finished, a finished round that reports no usage (it still makes the totals unknown for good), the review executor's totals, native Builds, stop reasons, exit codes, the usage-limit checkpoint and its resume, and the events of the run log and the run record. The Intents build-output-reports-executor-spend and external-build-goal-recovery keep passing unchanged.

The package's stand-in executor hides this fault: `fakeSession.Round` in build/executor_test.go replaces the result of a failing round with an empty one. Change it to return the scripted result together with the error. The acceptance scenarios use that stand-in and stay red until it does. Add the Go tests listed under Tests in package `build` with `newFakeExecutor`, `useExecutor` and `harnessUsage`, without a model or network; names starting with `TestAcceptanceFailedRound` or `acceptanceFailedRound` are taken by the acceptance fixture.

## Proof size
- `features/steps/failed-round-usage-reaches-totals__driver/fixture_test.go.txt` is a Go test compiled into package `build` with `-overlay`, because the scripted stand-in executor, the fixture repository and the resume of a stopped Build exist only as unexported test helpers of that package. No existing step runs a Build over a scripted list of finished and failing rounds. It holds one test; the rounds and all expected values are in the feature.

## Decisions
- The totals of the Build's own external executor start unknown with the executor's declared usage source, and the first usage that is counted becomes the total instead of being added to an unknown total (decision: D1, round 1) (constraint: ExecutorUsage.Plus in kogen-executor is used as it is) (evidence: build/executor_external.go; consumes/kogen-executor/core_test.go) (source: request)
- A round that returns an error together with a non-empty usage has that usage counted once, at the point where drive receives the round's error, which covers failed rounds and rounds stopped by the protected-file or HEAD check (decision: D2, round 1) (constraint: runGuardedRound is shared with the external review and does not count anything) (evidence: build/builder.go; build/executor_external.go; build/host.go) (source: request)
- executor.rounds counts only rounds that ended without an error, and a failed round changes no other field of the executor state than its usage (decision: D3, round 1) (evidence: build/builder.go; build/executor_external.go) (source: request)
- A finished round that reports no usage still makes the totals unknown for good, so later usage does not replace them; the totals count as not yet started only while executor.rounds is 0 and no count or cost is known (decision: D4, round 1) (evidence: build/executor_external.go) (source: request)
- A failed round's usage is non-empty when it reports at least one of input, cached, output, reasoning or cost; a usage value that names only a state or a source reports nothing and leaves the totals as they were (decision: D5, round 1) (evidence: build/executor_external.go) (assumption: the pinned antigravity adapter was read to return such a figureless usage with a failed round, and treating it as no usage is the intended reading of the request) (source: request)
- A round that returns without an error but with an unknown ending is stopped as executor/protocol as today, is not counted in executor.rounds, and has the usage it reported counted like any other failed round (decision: D6, round 1) (evidence: build/executor_external.go; build/executor_test.go) (assumption: the request does not name this case; it follows from its rule that totals are unknown only until a round has reported usage) (source: request)
- Which usage an executor returns with an error stays the executor's own matter, and this change counts what arrives (decision: D7, round 1) (evidence: go.mod) (assumption: the pinned claude-code adapter was read to return an empty result with its own failures, so such rounds show as unknown until a kogen-executor release returns their usage) (source: request)

## Source comparison
- Addressed: Need 1 to 5 are the five numbered rules above; the scenarios of acceptance.feature decide each of them.
- Addressed: the four acceptance cases of the request and the case it wants kept covered are the scenarios on a first round failing without and with usage, a later round failing with usage, the protected-file stop, and a later round failing without usage.
- Addressed: the HEAD check named in Need 3, and the usage-limit resume and the finished round without usage named as unchanged, each have one scenario.
- Addressed: the stand-in executor's change is stated above and is needed for the scenarios to pass.
- Superseded: the initial zero counts, zero cost and `complete` state of the executor totals are removed.
- Omitted: the Build of 22 December is motivation only and is not reproduced.

## Tests
- A first round that fails without usage leaves the totals unknown and executor.rounds at 0: add a Build test over the stand-in executor in package build (regression)
- A first round that fails with usage has it counted as the total with executor.rounds at 0: add a Build test in package build (regression)
- A later round that fails with usage adds it to the finished rounds: add a Build test in package build (regression)
- A finished round stopped with candidate/baseline_changed has its usage counted: add a Build test in package build (regression)
- A later round that fails without usage, or with a usage that reports no figure, leaves the totals as they were: add a Build test in package build (regression)
- A round with an unknown ending has its reported usage counted and is not counted in executor.rounds: add a Build test in package build (regression)
- A failed round stopped by the HEAD check has its usage counted: the acceptance scenario (scenario)
- Totals carry through usage-limit stops and resumes, and a finished round without usage makes them unknown: the acceptance scenarios (scenario)
- Totals of Builds in which every round finished stay the same: the external executor and recovery tests of package build (existing)
- none for work over a collection: a Build adds one usage per round and processes no collection of records (existing)

## Feasibility
- none
