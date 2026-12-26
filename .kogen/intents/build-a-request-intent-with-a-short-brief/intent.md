# Build request Intents with a short brief

Slug: build-a-request-intent-with-a-short-brief
Model: not applicable — building a request Intent changes brief formatting, acceptance gating, package facts, and verification flags without introducing new state transitions
Acceptance:
- .kogen/intents/build-a-request-intent-with-a-short-brief/acceptance.feature
- features/steps/build-a-request-intent-with-a-short-brief__steps.js
- features/steps/build-a-request-intent-with-a-short-brief__driver/main.go

Allow Build to run a request Intent (identified by `review.IsRequestIntent`) with an empty `Acceptance:` list and no `acceptance.feature`, using a lean builder brief and normal verification with `verify.Input.Scenarioless` enabled, while pinning the landed prerequisite module versions and keeping every non-request Intent unchanged.

Apply the change from source branch `lab/tiny-kogen-20261225`, commit `8c5370b3bf9492811ff6fe81e6a5a5618a23daee`, and pin the landed prerequisites in `go.mod` and `go.sum`:
- `github.com/KogenAI/kogen-verification` at `f40ef2070e1ec9cb6775a10a1e9633f02a955b7e` (`v0.0.0-20261226040224-f40ef2070e1e`)
- `github.com/KogenAI/kogen-executor` at `c8650ee652c84994cdba1b6b3c047005eef0c760` (`v0.0.0-20261226040720-c8650ee652c8`)
- `github.com/KogenAI/kogen-review` at `7fc199ba3f0f7eafb41a5b4a7799e43192ad797e` (`v0.0.0-20261226042956-7fc199ba3f0f`)

Required behavior:
- A request Intent with an empty `Acceptance:` list and absent `acceptance.feature` passes `missingAcceptance`, returns empty expected scenarios from `expectedScenarios`, declares no one-time proofs (`oneTimeProofs` returns `nil`) and no design references (`designReferences` returns `nil`), writes `.kogen/local/packages/<slug>.json` with `package_state` set to `"valid"`, and runs normal verification with `verify.Input.Scenarioless` set to `true` (not `verifyPureRemoval`).
- Its builder brief has `Lean: true`, wraps the Intent in a markdown code fence longer than any backtick run inside the Intent text, and includes Build knowledge (`.kogen/local/knowledge/build.md`) and `model.qnt` when present, stage navigation, configured commands, exact protected replacement notice when present, `# Protected paths (never edit)`, and `# Working rules` (including the silencing, shared test support, and historical files notices). It omits `README.md`, testing rules, source provenance, `# Acceptance feature`, and the file list.
- Opening message blocks omit an empty dynamic text block (`openingBlocks`), and `loop.GoalLoop.Intent` receives the full brief (`Stable` and `Dynamic`) when `brief.Lean` is true so native stall recovery carries the whole brief. The native builder system prompt (`build/prompts/goal-builder.md`) stays unchanged.
- Every other Intent (including pure removals and standard Intents that happen to contain a `## Request` heading without the request-Intent marker) gets the same brief, verification, and package facts as before.
- Update the recorded reviewer prompt hash in `build/review_test.go` to `2a5d4fb6225312df9bd26803e4a74e903f20edfe6709c5cf443e67ba924e24ae` and regenerate `build/testdata/reviewretry/approve.wire.json` and `build/testdata/reviewretry/changes.wire.json` via `go test ./... -update` for the `kogen-review` tip prompt change citing passed configured checks, changing nothing else in those golden files.
- Add the six unit and integration tests in `build/request_intent_test.go` so that the request's verification command exits 0:
  `test "$(go test ./build -run '^TestRequestIntentMarker$|^TestBuilderBriefFenceHandlesBackticksInIntent$|^TestRequestIntentGetsTheShortBrief$|^TestModelIntentKeepsTheWholeBrief$|^TestRequestIntentIgnoresQuotedDesignReference$|^TestRequestIntentBuildWritesValidPackageFacts$' -v | grep -c '^--- PASS')" -eq 6`

## Proof size
`features/steps/build-a-request-intent-with-a-short-brief__driver/main.go` is required because no existing step or fixture in this repository runs `build.Build` against a scripted local provider to inspect the builder's opening and stall-recovery request blocks and written package facts for a scenarioless request Intent.

## Decisions
- Recognize request Intents via review.IsRequestIntent and allow builds without acceptance.feature when Acceptance is empty, using normal verification with verify.Input.Scenarioless instead of verifyPureRemoval and recording package_state valid in .kogen/local/packages/<slug>.json (decision: D1, round 1) (constraint: Non-request Intents and pure removals keep their existing verification and package facts paths) (constraint: Quoted one-time proofs and kogen-design-reference blocks inside request Intents are ignored) (evidence: build/build.go; build/oneproofs.go; build/design_comparison.go; build/state.go) (source: request)
- Send a lean single-block opening brief with executor.Brief Lean set to true for request Intents without README, testing rules, source provenance, acceptance feature, or file list, widening the Intent fence past any embedded backtick run, omitting empty dynamic blocks in openingBlocks, and passing the full brief to loop.GoalLoop.Intent for native stall recovery while keeping build/prompts/goal-builder.md unchanged (decision: D2, round 1) (constraint: Native builder system prompt build/prompts/goal-builder.md stays byte-identical) (constraint: Non-request Intents keep the full two-block brief and file list) (evidence: build/builder.go; build/executor_native.go; build/goal.go; build/prompts/goal-builder.md) (source: request)
- Pin github.com/KogenAI/kogen-verification, github.com/KogenAI/kogen-executor, and github.com/KogenAI/kogen-review in go.mod and go.sum to their landed prerequisite commits (decision: D3, round 1) (constraint: go.mod and go.sum pin the exact landed prerequisite commits) (evidence: go.mod) (source: request)
- Update the recorded reviewer prompt hash in build/review_test.go and regenerate build/testdata/reviewretry/approve.wire.json and build/testdata/reviewretry/changes.wire.json using go test ./... -update for the kogen-review tip prompt change citing passed configured checks, changing nothing else in those golden files (decision: D4, round 1) (constraint: Regenerate only build/testdata/reviewretry/approve.wire.json and build/testdata/reviewretry/changes.wire.json via go test ./... -update with no unrelated golden changes) (evidence: build/review_test.go; build/k_reviewretry_valid_test.go) (source: request)

## Source comparison
- addressed: apply source commit `8c5370b3bf9492811ff6fe81e6a5a5618a23daee` from branch `lab/tiny-kogen-20261225` and pin landed prerequisites `kogen-verification` `f40ef2070e1ec9cb6775a10a1e9633f02a955b7e`, `kogen-executor` `c8650ee652c84994cdba1b6b3c047005eef0c760`, and `kogen-review` `7fc199ba3f0f7eafb41a5b4a7799e43192ad797e` in `go.mod` and `go.sum`; source Request; contract prose, Decision D3, and Scenario 4.
- addressed: request Intent with empty `Acceptance:` builds without `acceptance.feature`, declares no one-time proofs or design references, writes valid package facts, and runs normal verification with `Scenarioless`; source Request; contract prose, Decision D1, and Scenario 1.
- addressed: lean brief with widened backtick fence, Build knowledge and model when present, configured commands, protected paths, working rules and notices, no README/testing rules/source provenance/file list, no empty text block, full brief on native stall recovery, unchanged `build/prompts/goal-builder.md`; source Request; contract prose, Decision D2, Scenarios 1 and 2.
- addressed: every other Intent keeps the same brief, verification, and package facts; source Request; contract prose, Decisions D1 and D2, and Scenario 3.
- addressed: updated reviewer prompt hash in `build/review_test.go` and regenerated `build/testdata/reviewretry/approve.wire.json` and `build/testdata/reviewretry/changes.wire.json` for `kogen-review` tip citing passed configured checks; source Request; contract prose, Decision D4, and Tests.
- addressed: required six-test acceptance command literal `test "$(go test ./build -run '^TestRequestIntentMarker$|^TestBuilderBriefFenceHandlesBackticksInIntent$|^TestRequestIntentGetsTheShortBrief$|^TestModelIntentKeepsTheWholeBrief$|^TestRequestIntentIgnoresQuotedDesignReference$|^TestRequestIntentBuildWritesValidPackageFacts$' -v | grep -c '^--- PASS')" -eq 6`; source Request; contract prose and Tests.

## Tests
- Request Intent marker recognition: TestRequestIntentMarker in build/request_intent_test.go (unit)
- Widened backtick fence for embedded code blocks in request Intent brief: TestBuilderBriefFenceHandlesBackticksInIntent in build/request_intent_test.go (unit)
- Lean short brief and full-brief stall recovery for request Intents: TestRequestIntentGetsTheShortBrief in build/request_intent_test.go (unit)
- Full brief preservation for non-request Intents: TestModelIntentKeepsTheWholeBrief in build/request_intent_test.go (unit)
- Quoted kogen-design-reference blocks ignored in request Intents: TestRequestIntentIgnoresQuotedDesignReference in build/request_intent_test.go (unit)
- End-to-end request Intent build without acceptance.feature writes valid package facts: TestRequestIntentBuildWritesValidPackageFacts in build/request_intent_test.go (integration)
- Reviewer prompt hash and review retry wire goldens match kogen-review tip: TestTheReviewerApprovesUnchangedCodeWithoutRepairs in build/review_test.go and TestKReviewRetryUnchangedValidRequests in build/k_reviewretry_valid_test.go (existing)
- End-to-end request Intent build, lean brief, stall recovery, non-request preservation, and go.mod pins: acceptance scenarios in acceptance.feature (scenario)

## Feasibility
- none
