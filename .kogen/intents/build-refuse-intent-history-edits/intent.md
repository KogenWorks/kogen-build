# Refuse edits to earlier Intent files

Slug: build-refuse-intent-history-edits
Model: not applicable — stateless predicate checks over tracked paths and AllowedProtected
Acceptance:
- .kogen/intents/build-refuse-intent-history-edits/acceptance.feature
- features/steps/build-refuse-intent-history-edits__steps.js
- features/steps/build-refuse-intent-history-edits__driver/history_test.go

Remote `KogenWorks/kogen-build` added a `b.allowsEdit(rel)` exemption in `build/history.go:230-235` (`refuseHistoricalWrite`) and `build/history.go:264-275` (`historicalChanges`), backed by `build/protected_edits.go:17-23`. That bypass let `KogenWorks/kogen-canon@cd8ebd0e8a` mutate 5 earlier Intent `acceptance.feature` files when `intent.md` declared `This change edits protected file ...` lines.

This change restores unconditional immutability for earlier Intent files:
- `refuseHistoricalWrite` in `build/history.go` refuses any write to a tracked `.kogen/intents/<other>/**` path unconditionally, with no `b.allowsEdit` exemption.
- `historicalChanges` in `build/history.go` refuses any modification to a tracked `.kogen/intents/<other>/**` path regardless of `b.allowsEdit` (explicit retirement deletion handling stays unchanged).
- `allowsEdit` in `build/protected_edits.go` returns `false` for any path under `.kogen/intents/`, so `.kogen/intents/<other>/**` paths cannot be exempted from immutability via `AllowedProtected`.
- Non-intent protected files keep their existing `AllowedProtected` behavior.

Out of scope:
- Do not switch the active intent read path to `.kogen/runs/<slug>/` or edit build prompts in this item.
- Do not modify `.kogen/intents/` in `kogen-canon` or any other repository.
- Do not remove `history.go` cross-intent tracking in this item.

## Decisions
- Earlier Intents' files are protected history: remove the `b.allowsEdit(rel)` exemption in `refuseHistoricalWrite` and the `b.allowsEdit(p)` exemption in `historicalChanges` in `build/history.go` so tracked `.kogen/intents/<other>/**` paths are refused unconditionally (evidence: build/history.go; build/executor_native.go; build/commit.go) (source: request)
- Return `false` from `allowsEdit` in `build/protected_edits.go` for any path with prefix `.kogen/intents/` so `AllowedProtected` cannot exempt `.kogen/intents/<other>/**` paths from immutability, while keeping non-intent protected files supported (evidence: build/protected_edits.go; build/build.go; build/core_state.go) (source: request)
- Update the existing tests that currently assert the removed `.kogen/intents/other/acceptance.feature` bypass (`TestAllowedEarlierIntentWriteSucceeds` in `build/history_refusal_test.go`, `TestAllowedHistoryEdit` in `build/history_test.go`, `TestAllowedHistoryEditAndRetirementNeedNoProtectPattern` in `build/history_sidecar_test.go`, and `TestScreenBuildWithAnAllowedProtectedEditLands` in `build/screen_test.go`), and keep non-intent protected file tests in `build/protected_edits_test.go` passing (evidence: build/history_refusal_test.go; build/history_test.go; build/history_sidecar_test.go; build/screen_test.go; build/protected_edits_test.go) (source: request)
- Do not switch the active intent read path to `.kogen/runs/<slug>/`, do not edit build prompts, do not modify `.kogen/intents/` in `kogen-canon`, and do not remove `history.go` cross-intent tracking (source: request)
- Remove the b.allowsEdit exemption from refuseHistoricalWrite and historicalChanges in build/history.go and return false from allowsEdit in build/protected_edits.go for any path with prefix .kogen/intents/. (decision: D1, round 1) (constraint: Tracked .kogen/intents/<other>/** paths are refused unconditionally by refuseHistoricalWrite, historicalChanges, and allowsEdit even when present in AllowedProtected.) (evidence: build/history.go; build/protected_edits.go; build/core_state.go; build/executor_native.go; build/commit.go) (source: request)
- Update the four existing tests that asserted the old .kogen/intents/ bypass (TestAllowedEarlierIntentWriteSucceeds in build/history_refusal_test.go, TestAllowedHistoryEdit in build/history_test.go, TestAllowedHistoryEditAndRetirementNeedNoProtectPattern in build/history_sidecar_test.go, and TestScreenBuildWithAnAllowedProtectedEditLands in build/screen_test.go) to match unconditional immutability of earlier Intent files, and keep build/protected_edits_test.go non-intent tests passing. (decision: D2, round 1) (constraint: Update existing tests that previously expected AllowedProtected edits to .kogen/intents/other/acceptance.feature to succeed, while keeping non-intent protected file tests passing.) (evidence: build/history_refusal_test.go; build/history_test.go; build/history_sidecar_test.go; build/screen_test.go; build/protected_edits_test.go) (source: request)

## Source comparison
- `refuseHistoricalWrite` (`build/history.go:230-235`): addressed; removes `b.allowsEdit(rel)` exemption so writes to tracked `.kogen/intents/<other>/**` paths are refused unconditionally.
- `historicalChanges` (`build/history.go:264-275`): addressed; removes `b.allowsEdit` exemption so modifications to tracked `.kogen/intents/<other>/**` paths are refused regardless of `AllowedProtected`.
- `allowsEdit` (`build/protected_edits.go:17-23`): addressed; returns `false` for `.kogen/intents/` paths while leaving non-intent protected files unchanged.
- Existing tests asserting `.kogen/intents/other/acceptance.feature` edits succeed (`build/history_refusal_test.go`, `build/history_test.go`, `build/history_sidecar_test.go`, `build/screen_test.go`): addressed; update to reflect unconditional immutability of earlier Intent files (and use a non-intent protected file in `TestScreenBuildWithAnAllowedProtectedEditLands`).
- Request literals preserved: `KogenWorks/kogen-build`, `KogenWorks/kogen-canon@cd8ebd0e8a`, `acceptance.feature`, `intent.md`, `This change edits protected file ...`, `.kogen/runs/<slug>/`, `.kogen/intents/`, `kogen-canon`, `history.go`.

## Tests
- `refuseHistoricalWrite` refuses a tracked `.kogen/intents/<other>/**` path even when `AllowedProtected` lists it: unit test in `build/history_refusal_test.go` updating `TestAllowedEarlierIntentWriteSucceeds` to assert refusal (unit)
- `historicalChanges` refuses a modified tracked `.kogen/intents/<other>/**` path even when `AllowedProtected` lists it: unit tests in `build/history_test.go` (`TestAllowedHistoryEdit`) and `build/history_sidecar_test.go` (`TestAllowedHistoryEditAndRetirementNeedNoProtectPattern`) updated to assert `history_changed` refusal for the edit (unit)
- `allowsEdit` returns `false` for `.kogen/intents/<other>/**` paths and `true` for non-intent protected files listed in `AllowedProtected`: unit test in `build/protected_edits_test.go` (unit)
- Non-intent protected files keep working with `AllowedProtected`: `TestAllowedProtectedEditLandsAndIsNamedToTheBuilder`, `TestRefusesDropProtectSibling`, `TestRefusesAllowedSymlinkHardlink` in `build/protected_edits_test.go`, and `TestScreenBuildWithAnAllowedProtectedEditLands` in `build/screen_test.go` updated to use a non-intent protected file (existing)

## Proof size
The acceptance package uses a small Go overlay test helper (`features/steps/build-refuse-intent-history-edits__driver/history_test.go`, tagged `kogen_history_acceptance`) so the scenarios directly exercise the unexported `package build` methods `refuseHistoricalWrite`, `historicalChanges`, and `allowsEdit` without modifying the checkout or depending on unwritten Build test names.

## Feasibility
- none
