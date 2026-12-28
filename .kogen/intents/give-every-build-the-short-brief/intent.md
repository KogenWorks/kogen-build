# Give every build the short brief

Slug: give-every-build-the-short-brief
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### give-every-build-the-short-brief

Depends-on: kogen-executor/0871d6f4-7d6e-4742-b939-0ec176af87e9

### Problem

A request Intent gets a short brief, but every other Intent still gets the long one: provenance, README, testing rules, the long guidance on existing tests and a file list. The builder reads and pays for all of it in every round. Lab experiment builder-prompt-climb-20261224 found the short brief and no file list the cheaper one with no lost task.

### Need

Fetch branch `lab/passed-results-2` (one commit on 8849e92eea64e02005483d69a20015845bc8b335, root tree `15710f81e0c91aa48ad1651846f9989819df525f`) and apply its changes to the working tree, uncommitted, with `git diff --binary 8849e92eea64e02005483d69a20015845bc8b335 FETCH_HEAD | git apply`; write nothing else. The commit:

- gives every Intent the brief a request Intent gets today: Intent, knowledge, model, navigation, configured commands, protected paths and working rules, with the baseline evidence behind it;
- adds, for an Intent with an acceptance feature, the feature, its run line and one short rule on changing code and tests in place;
- removes the long brief, the file list with its fitting step and tests, and the long reuse guidance, with no switch;
- gives the goal loop the whole brief in every case;
- updates the living spec and the recorded prompt fixtures to match.

It changes these 21 files: under `build/`: `build_test.go`, `builder.go`, `context.go`, `context_external_test.go`, `executor_native_test.go`, `executor_test.go`, `file_index.go`, `file_index_test.go`, `golden_test.go`, `goal.go`, `inventory_fit_test.go`, `loop_knobs_test.go`, `prompt_text.go`, `request_intent_test.go`, `shared_support_test.go`, `testdata/context-external-golden.json`, `testdata/context-golden.json`, `testdata/named-feedback-compat.json`; `spec/features/01-build-and-custody.feature`, `spec/prose/01-build-and-custody.md`, `spec/spec_test.go`.

For Shape: do not write files in the checkout and do not submit a blocked report. The diff is above the 8-file and 65,536-byte limits. Defer the controls: in controls.json give a "deferred" reason naming that size and `lab/passed-results-2`, omit "correct", and list every scenario of acceptance.feature under "unproven" with needs `build/builder.go`.

Unchanged: the protected paths, the checks, the acceptance run, the review and the commit. Earlier Intents are history; the unit tests stay green.

Evidence: Lab experiment builder-prompt-climb-20261224 (product kogen), step confirm-whole-build: one whole Build per task of the built change landed all 5 tasks, each Build session cheaper than the stored stock session (4 small tasks 0.396 USD against 0.748). The same build passed the run of Lab experiment tiny-kogen-on-gemini-20261224, step confirm-built-change: 8 of 8 tasks passed, 20 of 22 planted faults stopped, 0 of 5 correct changes blocked.

### Acceptance

Each fails on main and passes after, run from the repository root.

```sh
test ! -e build/file_index.go
! grep -qE 'agent\.TestingRules|# Project instructions' build/builder.go
grep -q 'changeRule' build/builder.go && ! grep -rq 'reuseExistingTestsNotice' build
! grep -rq 'fitInventory' build
```


Landed prerequisites:
kogen-executor/0871d6f4-7d6e-4742-b939-0ec176af87e9 d7e84bfc52249d63631bb26eb4880f34738fb0a9
