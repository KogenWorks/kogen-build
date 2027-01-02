# Build Lifecycle and Custody

## Pre-run refusals create no run (`@BLD-1`)

Before creating `.kogen/local/runs/<id>`, `build.Build` refuses:

- an unapproved Intent (`intent/not_approved`, exit `5`),
- an Intent modified after approval (`intent/changed_since_approval`, exit `1`),
- a spec file of the Intent that differs in bytes or presence from the approved checkout, or an uncommitted spec file that the Intent names while no readiness record counts (`intent/changed_since_approval`, exit `1`, naming the file and `kogen intent approve <slug>`),
- a dirty working tree outside Intent files, provided files and the Intent's spec files (`environment/dirty_tree`, exit `5`, listed by name),
- a provided file that is missing, changed or reached through a symlink, or a listed path that is not clean and relative or is inside `.git` or `.kogen` at any depth (`environment/provided_files`, exit `5`),
- a missing `acceptance.feature` on a non-request Intent without valid one-time proofs (`intent/missing_acceptance`, exit `1`),
- a repository without Git commit identity (`environment/git_identity_missing`, exit `3`).

None of these refusals creates a run folder or moves HEAD.

A provided file is one that `<git directory>/kogen-provided/<slug>.json` lists with its SHA-256. The Build may start with it uncommitted, protects it like the baseline and commits it in the Build commit. Nothing else commits it.

A spec file is `spec/quint/*.qnt` or `spec/features/*.feature`, directly in that folder. The spec files of an Intent are those whose repository-relative path the Intent text contains and whose bytes in the approved checkout, new or changed, differ from the approval's base commit. The approved checkout is the `candidate_tree` of `.kogen/local/readiness/<slug>.json`; that record counts only when its `sha256` and `head` equal the approval's `sha256` and `base`, its tree is readable and it was not rewritten after the approval file. The Build may start with these files uncommitted, protects them like provided files with their approved bytes, gives them to the builder and the reviewer as protected paths, keeps them through resume, correction and recovery, and commits them in the Build commit. An Intent without spec files needs no readiness record.

## Native Build landing and already-present handling (`@BLD-2`)

When an approved Intent passes verification and independent review approves the exact green tree, `build.Build` creates one verified commit on HEAD, removes the approval file, and exits `0`. When the verified candidate tree already matches HEAD's tree, `build.Build` exits `0` without adding an extra commit.

## Request Intents receive a short brief and write scenarios (`@BLD-3`)

An approved request Intent (`Model: not applicable — the request is the whole contract` before the first `## ` heading and a `## Request` section) may start without `acceptance.feature`; its builder writes `acceptance.feature` (and `model.qnt` when the request has state, order or concurrency) inside the same Build, keeping `intent.md` unchanged. Every Build sends the builder a short brief that omits `README.md`, `docs/testing-rules.md`, and a file index; an Intent with `acceptance.feature` gets that feature and its run command, and one without gets scenario-writing instructions. A Build whose Intent ends with no scenario refuses to commit and says `no scenario`, unless the builder states that nothing observable changes (`@BLD-10`).

## Protected baseline and historical-file custody (`@BLD-4`)

- On a first shell edit to an approved baseline file, Build restores the approved bytes once and warns the builder; a second edit stops the Build as `candidate/baseline_changed` without committing.
- Editing a tracked file owned by an earlier Intent through `write_file` or `replace_text` is refused at once, naming the owning Intent, while the Build continues; changing one by another means stops commit as `candidate/history_changed` unless the Intent allows that edit.
- A standalone affirmative retirement sentence in the approved Intent (`This change retires <path>.`) permits deleting that retired file, while editing it remains refused as `candidate/history_changed`.

- The standalone sentence `This change retires all earlier Intent folders.` permits deleting, never editing, any tracked file in `.kogen/intents/<slug>/` of every earlier Intent, and releases no other file; the builder is told so. Step files and drivers named after an earlier Intent stay protected, also when its folder was removed by an earlier commit.

## Allowed protected edits (`@BLD-5`)

A standalone `This change edits protected file <path>: <reason>.` line in the Intent, bound by the approval as `allowed_protected`, lets the builder and Review edit that one protected file for that reason. A declaration that cannot be allowed stops the Build as `intent/protected_edits`, and one that differs from the approval as `intent/changed_since_approval`, both before any run. The candidate's `.kogen/project.yaml` is used for verification only when it is allowed and passes the protected-edit integrity checks. A failed integrity check is the red `protected-edit-integrity` check. A verification pass with allowed protected edits requires every configured check and reuses one that already passed on the same tree and environment, except when `.kogen/project.yaml` is among them, in which case every check runs. An allowed file that becomes a symlink or a hard link stops the Build as `candidate/baseline_changed`, and integrity is checked again on the tree to be committed. Every other protected file keeps its baseline protection, also when an allowed config edit drops its `protect` entry.

## Verification safeguards: added silencing, out-of-scope pre-failing checks, and check applicability (`@BLD-6`)

- Adding an unpermitted lint-silencing comment fails verification with the synthetic `added-silencing` check; a standalone `This change silences <Rule> in <path>: <reason>.` sentence in the approved Intent permits it.
- A configured check that already fails on the untouched tree and is outside the Intent's scope is recorded in `Outcome.PreFailingChecks` (`failed_before_any_edit: true`); once all in-scope checks and acceptance pass, Build stops with `environment/repo_pre_failing` rather than asking the builder to repair unrelated code.
- When `.kogen/check-applicability.json` is listed in `protect`, an ordinary pass runs only checks matching changed path prefixes (plus `always_required` checks) when all changed paths are mapped, and runs all configured checks when any changed path is unmapped.

## No-progress stops, grounded blocker reports, and invalid-review retries (`@BLD-7`)

- Repeated text-only builder rounds that leave the same red tree unchanged do not re-run verification, open one fresh recovery conversation, and stop as `candidate/no_progress` with candidate edits preserved.
- When only a setup command failed and the builder then answers without an edit, Build runs the setup once more. If it still fails, Build stops as `environment/setup_failed` with the command, exit status and first output lines, with no further builder request; if it passes, Build continues. This does not apply while a setup repair Intent's setup is still unrepaired.
- A `report_blocker` call whose claimed protected path is not backed by a failure of the latest verification pass returns feedback without stopping; a backed `report_blocker` call stops as `candidate/build_blocked` with `BUILDER-REPORTED` classification.
- When independent review ends as `candidate/review_invalid`, Build automatically runs up to 3 fresh reviews of the verified tree before stopping with a `review_only` checkpoint.

## Screen Builds and external design comparison (`@BLD-8`)

- When a non-request Intent declares a `kogen-design-reference` block and start HEAD holds an executable `scripts/screen`, Build sends `scripts/screen` lines instead of the acceptance command, adds start-HEAD `features/` and `scripts/screen` to the protected baseline when Acceptance names no steps file, and runs acceptance once on start HEAD after the first green pass, stopping as `candidate/acceptance_passes_on_base` when every scenario already passes on start HEAD.
- For an external image-capable builder, a green pass with a kept capture is returned for visual comparison before Review; two consecutive unchanged rounds that do not open both the approved picture and the kept capture stop as `candidate/design_comparison_missing`.

## A proven patch is applied with no builder (`@BLD-9`)

A request Intent whose text holds a fenced `kogen-commit` block with one line, `<patch file> <root tree hash>`, names a patch file in the checkout (written by `git diff --binary` or `git format-patch`) and the root tree hash of HEAD's tree with only that patch applied. A block quoted inside another code fence does not count; of the others, the last counts. The patch file may be a provided file or an untracked file placed in the checkout; Build does not count it as an unexpected change and never commits it. Build verifies the patch against the starting HEAD in a temporary index without touching the checkout or fetching any branch, and refuses before any run if the block is malformed (`intent/proven_commit`), if the named file is missing or is not a regular file in the checkout, including a branch name such as `lab/change` (`intent/proven_patch`, naming it and saying to name a patch file), if the patch does not apply to the starting HEAD (`candidate/proven_apply`), or if the resulting tree differs from the named hash (`candidate/proven_tree`, naming both hashes). Each refusal leaves the checkout and patch file as they were. It needs no builder sign-in and sends no builder request: it applies the patch after the baseline checks, refuses with `candidate/no_scenario` if the Intent has no scenario, runs the usual verification and independent Review, lands one commit with the `Kogen-Intent` trailer without the patch file, and removes the patch file from the checkout after landing. A red check stops as `candidate/proven_red`. A blocking Review stops as `candidate/review_blocked`, and that Build cannot be resumed. Any change to the applied tree, by Review or by a check, stops as `candidate/proven_changed`. A HEAD that moved from the starting commit stops as `candidate/proven_base` before the checkout changes; the patch is never replayed onto another base. A request that repairs setup runs the whole setup again on the applied tree, and a command that still fails stops as `candidate/proven_red`.

## Lasting scenarios land with the change (`@BLD-10`)

The commit leaves out `.kogen/intents`, so a request Intent's Build puts the scenarios of an observable change under `spec/`, changing or removing an earlier promise instead of standing a second one beside it. The brief says so, and a green request Build whose commit adds, changes or removes no `spec/**.feature` fails the `lasting-spec` check; a lasting scenario that uses the Build's step files and fails in a fresh checkout of the commit fails it too. A builder whose change alters nothing observable writes only `# no observable change: <reason>` in `acceptance.feature`; the Build then runs the checks without scenarios and reports the reason. A step file of the commit that the Build adds or changes must be used by a feature file of the commit outside `.kogen/`, or the `step-files-used` check names it and nothing is committed. A proven patch and an unchanged-behaviour request owe no new scenario.

