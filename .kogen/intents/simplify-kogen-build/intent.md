# Remove the unused review retry output helper

Slug: simplify-kogen-build
Model: not applicable — deleting an unused test helper changes no state transitions.
Acceptance:
- .kogen/intents/simplify-kogen-build/acceptance.feature
- features/steps/simplify-kogen-build__digest.js

Delete only lines 161-172 of build/k_reviewretry_test.go: func reviewRetryToolOutputs and the blank line after it. Leave the separator after pinned113 and the allDelivered documentation intact. The unexported definition was the only whole-word match; there are no callers or dedicated tests to change. (evidence: build/k_reviewretry_test.go)

## Decisions
- The listed code is gone, the repository's own checks pass, no behaviour a test of real use covers changes. Keep make check and the existing tests unchanged. (evidence: Makefile; build/k_reviewretry_test.go) (source: request)
- Smallest thing that works: delete unused code; no code comments. Do not touch replace_text, GoalLoop or goal recovery code. Leave the baseline-cache removal at eb90785 alone. (source: request)

## Source comparison
- Addressed request item 1 and grep proof: opening scope and Remove only the unused helper verify the exact twelve-line deletion via a Shape-time SHA-256 of the remaining bytes, independent of checkout history.
- Addressed acceptance and exclusions: Decisions and Tests retain real-use checks and exclude separate work. The request's approximately 23 KB file exceeds the released builder's 16 KB limit; this is a tooling constraint, not authorization to split the file or change the builder.

## Tests
- Exact deletion with all other file bytes preserved: Remove only the unused helper (scenario)
- Preserve real-use behavior: make check including TestKReviewRetryFreshConversation, TestKReviewRetrySeparateAllowances and TestKReviewRetryReminderChoice (existing)

## Feasibility
- Computed the expected file digest after dropping lines 161-172 and identified the three existing tests. (probe 1: exit 0, 0.0 s)
- Generated unified patches for deletion, restoration and a leftover blank line. (probe 2: exit 0, 0.1 s)
