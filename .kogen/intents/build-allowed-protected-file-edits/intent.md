# Build allowed protected file edits

Slug: build-allowed-protected-file-edits
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### build-allowed-protected-file-edits
Depends-on: kogen-coordinator/332a8550-0728-492a-af56-79e79c9cbe80, kogen-verification/db43ba17-6c0d-42b3-b3fd-b81d0ffd2863, kogen-review/9a4cbcbc-49d4-449d-b10c-4c7db287389e

### Problem

`kogen-build` still enforces exact-byte replacements via `build/protected_transition.go` (`ProtectedDiffSHA256`, `protected-changes.json`), blocking lockfile regeneration (`package-lock.json`, `go.sum`) and dependency bumps whose tests must change with manifests.

### Need

Pin updated `kogen-coordinator`, `kogen-verification`, and `kogen-review` in `go.mod`/`go.sum`, delete `build/protected_transition.go` (no legacy route), and implement Intent-declared protected-file allowances:

- Add `build/protected_edits.go` and delete `build/protected_transition.go`:
  - At start, validate `project.ValidateProtectedEdits` and require exact match with `approval.AllowedProtected` (`intent/changed_since_approval` on drift/forgery); freeze `AllowedProtected []project.ProtectedEdit` (`json:"allowed_protected,omitempty"`) in `State` (`build/core_state.go`).
  - Define `builderProtected()` = `b.Baseline` minus `b.AllowedProtected`: native `write_file`/`replace_text` (`build/executor_native.go`) and external hooks permit only allowed protected paths and refuse `intent.md`, `acceptance.feature`, own Acceptance paths, and all other protected paths.
  - Retain `(b *Attempt) indexTree(path string)` (for `build/review_retry.go`) and `(s *State) verificationConfig()`: return candidate `project.ConfigPath` (keeping `s.Config.Models`) only after BOTH `project.CheckProtectedEdits` (against start `s.Config`/`s.Start`) and `project.ParseConfig` pass, else return `s.Config`.
  - Enforce `BaselineIntact()` against start `b.Baseline` and `b.Config.Protect` (dropping a `protect:` entry never unprotects a sibling), skip `b.AllowedProtected` in `baselineDiff()` so `BaselineRestored()` never reverts allowed edits, and reject symlinks/hardlinks (`Nlink > 1`) on every `b.AllowedProtected` path (incl. earlier-Intent files), stopping `candidate/baseline_changed` with no commit.
  - Update `historyIntact()` (`build/history.go`): earlier Intent files change only when in `AllowedProtected` (or delete when retired), else `candidate/history_changed`.
- Wire `AllowedProtected`:
  - `build/builder.go`: replace `# Exact protected replacements` (`b.protected`) with `# Allowed protected edits` (path and reason).
  - `build/build.go` & `build/oneproofs.go`: pass `AllowedProtected` and keep `in.Config = b.Config` (start config) for `verify.Verify`; bypass `b.verifyReusing` when `len(b.AllowedProtected) > 0`; use `b.verificationConfig()` only for `PassFeedback` and `verifyPureRemoval` checks.
  - `build/setuprepair.go`: drop `b.protected`; load candidate `project.ConfigPath` into `ready.Config` only after `project.CheckProtectedEdits` and `project.ParseConfig` pass.
  - `build/host.go`: pass `Protected: b.builderProtected()` to `review.Tools.Native`, and `Protected: b.Baseline, AllowedProtected: b.AllowedProtected` in `review.Candidate`.
  - `build/commit.go`: verify `BaselineIntact()`, `historyIntact()`, and `project.CheckProtectedEdits` on the final landing tree before committing.
  - `build/maintained.go`: drop `b.protected`; always enforce `b.BaselineDigests[m.Path]`.
  - `build/resume.go`, `build/affected.go`, `build/continuation.go`: drop `ProtectedTransition`/`b.protected`; skip `affectedFirst` when `len(b.AllowedProtected) > 0` and gate `continuation.go` ledger lookup on `len(b.AllowedProtected) == 0`; Resume checks `slices.Equal(b.AllowedProtected, marked.AllowedProtected)` and uses `b.BaselineIntact()` when `len(b.AllowedProtected) > 0`.
  - `build/silencing.go`: exclude `b.builderProtected()` and add `"protected-edit-integrity"` to `isSyntheticCheck`.
- Update `build/prompts/goal-builder.md` and `build/prompts/builder.md` to allow protected edits only under `This change edits protected file <path>: <reason>.` without weakening checks; regenerate all 5 goldens (`prompts_golden.json`, `reviewretry/approve.wire.json`, `reviewretry/changes.wire.json`, `context-external-golden.json`, `named-feedback-compat.json` under `build/testdata/`).
- Update `build/review_test.go` (strip `review.ProtectedEditsRule` in line 148's prompt hash), `build/history_test.go`, `build/history_sidecar_test.go`, `build/commit_failed_resume_test.go`, `build/screen_test.go`, `spec/features/01-build-and-custody.feature`, `spec/prose/01-build-and-custody.md`, `spec/spec_test.go` (`@BLD-5`); add `build/protected_edits_test.go`:
  - `TestRefusesSelfGrantIntent`, `TestRefusesDropProtectSibling`, `TestRefusesAllowedSymlinkHardlink` (`candidate/baseline_changed`, no commit),
  - `TestRejectsAllowedApprovalDrift` (`intent/changed_since_approval`).

Unchanged: repo config, other Build/Resume/Review behavior, `go build ./...`, `go vet ./...`, `go test ./...`, `sh spec/check.sh`. Earlier Intents are history.

### Acceptance

Each fails on main and passes after, from repo root.

1. `build/protected_transition.go` is gone, `build/protected_edits.go` exists, `build/prompts/goal-builder.md` names explicit Intent protected edits, and no `ProtectedDiff` or `protected-changes.json` remains in `build/` or `spec/`: `test ! -f build/protected_transition.go && test -f build/protected_edits.go && grep -q 'This change edits protected file' build/prompts/goal-builder.md && ! grep -rnE 'ProtectedDiff|protected-changes\.json' build/ spec/`
2. All 4 new tests exist and pass: `grep -qE '^func TestRefusesSelfGrantIntent\(' build/protected_edits_test.go && grep -qE '^func TestRefusesDropProtectSibling\(' build/protected_edits_test.go && grep -qE '^func TestRefusesAllowedSymlinkHardlink\(' build/protected_edits_test.go && grep -qE '^func TestRejectsAllowedApprovalDrift\(' build/protected_edits_test.go && go test -v -count=1 ./build -run '^(TestRefusesSelfGrantIntent|TestRefusesDropProtectSibling|TestRefusesAllowedSymlinkHardlink|TestRejectsAllowedApprovalDrift)$'`


Landed prerequisites:
kogen-coordinator/332a8550-0728-492a-af56-79e79c9cbe80 484851cd2d186af5a6413e496271868371954707
kogen-verification/db43ba17-6c0d-42b3-b3fd-b81d0ffd2863 6d08f7bac6bce2e19716ff52eef8eb105ddcf2db
kogen-review/9a4cbcbc-49d4-449d-b10c-4c7db287389e 2c475a2afca0be1a27bf90985501c929079d430a
