# Repair the spec check on red main

Slug: repair-main-f86c1b9f
Model: not applicable — a test fixture repair with no product state
Acceptance:
- .kogen/intents/repair-main-f86c1b9f/acceptance.feature
- features/steps/repair-main-f86c1b9f__steps.js

Commit `f86c1b9fb1a035bc94464f3b0006f8e5eaf59b39` on `KogenWorks/kogen-build` `main` fails the declared check `sh spec/check.sh`:

```
y.feature/Allowed_protected_edits_land_after_verification_with_the_edited_config_and_refuse_aliased_files (3.39s)
            spec_test.go:1284: allowed edit failed: exit=1 err=candidate/private_information: refused to commit private information; nothing was committed and edits are left in place:
                  .kogen/project.yaml:7: personal path ranNewCheck=true editedBytes=false
FAIL

exit 1
```

Cause: scenario `@BLD-5` in `spec/spec_test.go` has the builder add a check to `.kogen/project.yaml` whose command holds the absolute path of a temporary marker file. When the temporary folder is inside a named user's home folder, that added line is a personal path and Build rightly refuses to commit it. `t.TempDir` takes its parent from `GOTMPDIR` when it is set, otherwise from `TMPDIR`.

Change only the fixture of that scenario in `spec/spec_test.go`: the text the candidate adds to `.kogen/project.yaml` must hold no absolute temporary path, for example by running a script that the fixture repository commits before the Build. The scenario keeps proving that the newly added check ran, that the edited bytes landed and that a symlink stops without committing. The refusal of private information and every other product behaviour stay unchanged.

## Decisions
- Repair the repository so every declared check passes on `main`. (decision: D1, round 1) (evidence: .kogen/project.yaml; spec/check.sh) (source: request)
- The fault is in the `@BLD-5` fixture, not in the refusal: change `spec/spec_test.go` so the added check holds no absolute temporary path, and leave the private information scan and all other product code unchanged. (decision: D2, round 1) (constraint: do not weaken the private information refusal or any scenario assertion) (evidence: spec/spec_test.go; build/private_info.go; build/private_info_test.go) (source: request)

## Source comparison
- addressed: repair so every declared check passes on `main`; the only reported failure is `sh spec/check.sh`, covered by the acceptance scenario.

## Tests
- The spec check passes when temporary folders are inside a home folder: `sh spec/check.sh`, including `@BLD-5`, run by this Intent's acceptance with `TMPDIR` and `GOTMPDIR` set there (regression)
- A personal path added by a candidate is still refused: `build/private_info_test.go` (existing)

## Feasibility
- none
