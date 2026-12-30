# Resume, Continuation, Correction, Recovery, and Pure Removal

## Resume preflight refusals (`@RES-1`)

`build.Resume` refuses before creating any new run directory when:

- the Build ID is not 8 lowercase hexadecimal characters (`candidate/resume_unsupported`),
- the Build ID has no run directory (`candidate/resume_unsupported`),
- `checkpoint.json` has an unsupported version or malformed JSON (`candidate/resume_refused`),
- the candidate tree drifted on a non-blocked checkpoint (`candidate/resume_refused`),
- the approval file bytes changed (`candidate/resume_refused`),
- the staged Git index changed (`candidate/resume_refused`).

## Resuming stopped and landed Builds (`@RES-2`)

- Resuming a definite `StageCommitFailed` checkpoint starts a linked child run and commits the already verified and reviewed candidate directly without running builder rounds, verification checks, or review.
- Resuming a `StageLanded` Build reports already landed and exits `0` without adding a commit or creating a new run.

## Moved-base replay on commit-failed resume (`@RES-3`)

When HEAD advanced cleanly on a branch (not detached HEAD) after a `StageCommitFailed` stop with a non-conflicting commit touching no protected path, `build.Resume` replays the reviewed delta onto the new HEAD, runs fresh verification and fresh independent review, and commits on top of the moved HEAD. When the moved HEAD is detached, touches a protected path, or conflicts with the candidate delta, `build.Resume` refuses without modifying HEAD.

## Native continuation adapter (`@RES-4`)

- `ResumeInput.PrepareContinuation` observes native resume custody read-only (writing no Git objects into `.git/objects`, no run directories, and calling no models), returning `ContinuationPlan` with `HeldReason` on refusal, echoing caller `Binding`, and listing `RequiredRoles` and `RequiredChecks`.
- `ResumeInput.ExecuteContinuation` refuses a `nil` admission callback, a stale plan or changed binding, or an admission error before creating a run, and resumes cleanly to commit when re-observed evidence matches and admission succeeds.

## Corrected-candidate continuation (`@RES-5`)

- `ResumeInput.PrepareCorrection` refuses a Build whose recorded outcome is not `no_progress` and refuses a checkout edit to a protected baseline path or `.kogen/` path outside `.kogen/local/`.
- For a valid checkout fix on a `no_progress` Build, `ExecuteCorrection` runs fresh verification, independent review, and commit without builder rounds; if the corrected candidate fails checks it stops as `verification/correction_red` without review or commit; and re-executing the same plan after landing is refused without creating a second commit.

## Protected-blocker recovery (`@RES-6`)

- `build.Recover` refuses a relative output path, an output path inside the checkout, an existing output path, a non-`build_blocked` run, or candidate drift.
- For a valid `BUILDER-REPORTED` `build_blocked` run, `build.Recover` archives `before/`, `candidate/`, `manifest.json`, `correction.md`, `context.md`, and run custody into the new external directory, records `.kogen/local/recoveries/<id>.json` with `state: "cleaned"`, and reverts only the implementation delta while leaving protected files and the staged index unchanged.

## Pure-removal Intent with one-time proofs (`@RES-7`)

An approved non-request Intent with an empty `Acceptance:` list and a `- <name>: \`<command>\`` bullet under `## One-time proofs` verifies through its configured checks and one-time proof, and still must end with a scenario in `acceptance.feature`: a failing proof keeps verification red and blocks landing, no scenario refuses to commit with `no scenario`, and a passing proof with a scenario allows review and commit.
