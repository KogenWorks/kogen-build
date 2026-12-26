# Add a living spec checked by every Build

Slug: living-spec-checked-by-every-build
Model: not applicable — the change adds a test suite and one configured check and changes no product state
Acceptance:
- .kogen/intents/living-spec-checked-by-every-build/acceptance.feature
- features/steps/living-spec-checked-by-every-build__steps.js
- features/steps/living-spec-checked-by-every-build__control/observer.js

Intent scenarios are not run again on later Builds. This change adds a zero-dependency living behavioral specification under `spec/` and registers it in `.kogen/project.yaml` as the configured check `spec`, so that every later Build catches a broken promise. Today `spec/` does not exist and `.kogen/project.yaml` has no check named `spec`.

## Where the files come from

Fetch branch `lab/living-spec` of this repository. Its single commit is 59cc50e97bb9002d5643dcbb23e791b2209e72cf, with tree `8bdb75848fb224acd1bcff83eba816e946a1b514`, on top of d2c9991e480bf9b6f6476a895bc53ab9ee993e6e. It adds ten files under `spec/` and nothing else. Apply those files to the working tree, uncommitted and with `spec/check.sh` at mode 0755, for example `git fetch origin lab/living-spec` and then `git restore --source=FETCH_HEAD --worktree -- spec`. Everything below must be true whether or not the branch is reachable; if it is not, write the files from this Intent.

## What spec/ holds

- `spec/README.md` maps `build` and `cmd/kogen-build`, the `spec/` layout (`spec/prose/`, `spec/features/`, `spec/check.sh`) and `sh spec/check.sh`, and states why `spec/check.sh` runs no separate Quint model: `KogenWorks/kogen/spec/quint/` already maintains checked Quint models (`build.qnt`, `recovery.qnt`, `run_control.qnt`, `stages.qnt`), this repository keeps per-Intent models under `.kogen/models/`, and the Gherkin scenarios verify the stated invariants directly against the real package and binary.
- Three prose topic files, `spec/prose/01-build-and-custody.md`, `spec/prose/02-resume-and-recovery.md` and `spec/prose/03-cli-and-reconstruction.md`, where every `@` ID names a scenario.
- 21 executable Gherkin scenarios in three feature files, each scenario tagged with its ID on the line above it:
  - `spec/features/01-build-and-custody.feature`, 8 scenarios `@BLD-1`..`@BLD-8`: pre-run refusals; native landing and already-present handling; request Intents and short versus ordinary briefs; baseline auto-restore-once and historical-file custody with retirement deletion; exact protected replacements; added-silencing permissions, out-of-scope pre-failing checks and protected check-applicability policy; no-progress recovery, grounded `report_blocker` and 3 `review_invalid` retries; screen Builds and external design comparison.
  - `spec/features/02-resume-and-recovery.feature`, 7 scenarios `@RES-1`..`@RES-7`: resume preflight refusals; direct commit of `StageCommitFailed` and already-landed resume; moved-base replay and detached, protected and conflicting refusals; read-only `PrepareContinuation` and admission-gated `ExecuteContinuation`; `PrepareCorrection` and `ExecuteCorrection` for `no_progress` fixes; `build.Recover` archiving and cleaning of `BUILDER-REPORTED` `build_blocked` runs; pure-removal one-time proofs.
  - `spec/features/03-cli-and-reconstruction.feature`, 6 scenarios `@CLI-1`..`@CLI-6`: exit-2 `usage/invalid_arguments` JSON refusals; read-only `prepare-continuation`; standalone `build` JSON envelopes; Problem20 `reconstruct` holds and `absent` readback; phased `--stop-after preserved` and `fenced` durability, completion, idempotent replay and duplicate hold; read-only `reconstruction` readback and tampered-archive resume hold.
- A native Go runner, `spec/gherkin_test.go` and `spec/spec_test.go`, both `//go:build spec`, and the executable `spec/check.sh` (mode 0755). The script vets `./spec` with `-tags spec`, builds `cmd/kogen-build` and the spec test binary under `TMPDIR`, and runs all 21 scenarios offline in parallel with `-test.count=1`. It fails on a parse error, a missing `Then`, an unbound step, an unused binding, a prose and feature tag mismatch, or a broken assertion.

## Wiring the check

`.kogen/project.yaml` changes only through Kogen's protected replacement in `.kogen/intents/living-spec-checked-by-every-build/protected-changes.json`, a JSON array of `path`, `before`, `after` entries holding the padded base64 of the exact current and replacement file bytes. It keeps every existing line byte for byte and inserts only these two lines directly after the `run:` line of the `go-test` check:

```yaml
    - name: spec
      run: 'sh spec/check.sh'
```

The Build does not edit `.kogen/project.yaml` or the proposal itself.

## Boundaries

- Add no new Go module dependencies, and make no changes outside `spec/`, `.kogen/project.yaml` and this Intent's own files.
- Do not change production source under `build`, `cmd`, or `replay`, `go.mod`, `go.sum`, `Makefile`, or existing files under `features/steps`.
- No inline comments, docstrings, or TODOs in Go code beyond the `//go:build spec` line.
- Build, resume, recovery, continuation, correction, reconstruction, and standalone CLI behavior remain unchanged.
- Earlier Intents are history and existing unit, contract, and consumer tests stay green.

## Decisions
- The Build takes the ten files under spec/ from the lab/living-spec commit whose tree is 8bdb75848fb224acd1bcff83eba816e946a1b514 and writes them from this Intent only when the branch is not reachable (decision: D1, round 1) (assumption: the branch may be unreachable from the Build host; Shape reached it and saw sh spec/check.sh pass on its files over d2c9991 in a scratch clone) (source: request)
- The Intent names the configured check `spec` in its requirement text, so the Build treats that check failing on the untouched tree as in scope (decision: D2, round 1) (evidence: build/baseline.go) (source: request)
- Add a zero-dependency living specification under `spec/`: no new Go module dependencies, no changes outside `spec/`, `.kogen/project.yaml`, and this Intent's own files, and no inline comments, docstrings, or TODOs in Go code beyond the `//go:build spec` line. (source: request)
- In the three prose topic files every `@` ID names a scenario. (source: request)
- `spec/check.sh` runs all 21 scenarios offline in parallel with `-test.count=1`. (source: request)
- Acceptance observes the offline run by tracing the network calls of `sh spec/check.sh` with strace: traffic beyond the loopback interface fails it, and a broken command-line behaviour must still make the traced run fail (assumption: the Build host is Linux, has strace and lets it trace its own child processes) (source: request)
- Keep every existing line of `.kogen/project.yaml` byte for byte and insert only these two lines directly after the `run:` line of the `go-test` check. (source: request)
- Do not change production source under `build`, `cmd`, or `replay`, `go.mod`, `go.sum`, `Makefile`, or existing files under `features/steps`. (source: request)
- Build, resume, recovery, continuation, correction, reconstruction, and standalone CLI behavior remain unchanged. (source: request)
- Earlier Intents are history and existing unit, contract, and consumer tests stay green. (source: request)
- The implementation controls are deferred: the 10 files under `spec/` total 166,353 bytes, over Shape's 8-file and 65,536-byte limit for a correct implementation in `lab/living-spec`. (source: request)

## Source comparison
- Living spec under `spec/` with README, three prose files, three feature files with 8, 7 and 6 scenarios, Go runner and `spec/check.sh`: addressed in "What spec/ holds" and in the acceptance scenarios.
- Fetching `lab/living-spec` and applying its `spec/` files uncommitted, also true when the branch is unreachable: addressed in "Where the files come from".
- Protected replacement adding the `spec` check after `go-test`: addressed in "Wiring the check", `protected-changes.json` and the registration scenario.
- The five request Acceptance commands: each runs unchanged as a step of acceptance.feature.
- Running offline: addressed in the offline scenario.
- Each failure condition of the check: addressed in the last acceptance scenario.
- Boundaries and unchanged behaviour: addressed in "Boundaries" and Decisions; they are read from the checkout by Review.
- Deferred controls with every scenario unproven and needs `.kogen/project.yaml`: addressed in controls.json.

## Tests
- `sh spec/check.sh` runs the 21 scenarios of the living spec and passes: the first acceptance scenario and the configured `spec` check (scenario)
- `sh spec/check.sh` runs its scenarios offline: the offline acceptance scenario (scenario)
- Each feature file and prose topic carries matching scenario IDs: the ID acceptance scenario and the tag check in `spec/spec_test.go` (scenario)
- `spec/README.md` maps the packages and explains the missing Quint run: the README acceptance scenario (scenario)
- The spec runner is build tagged, comment free, formatted and vetted: the runner acceptance scenario (integration)
- `.kogen/project.yaml` registers the `spec` check after `go-test`: the registration acceptance scenario (scenario)
- The spec check fails on a parse error, a missing `Then`, an unbound step, an unused binding, a tag mismatch and a broken assertion: the last acceptance scenario (scenario)
- Build, resume, recovery, continuation, correction, reconstruction and standalone CLI behavior stay unchanged: the existing Go tests of `build`, `cmd/kogen-build`, `contract` and `consumes` (existing)

## Proof size
The request's five commands run as they are. The other steps observe what no existing step can, since this Intent may use no other Intent's bindings. The offline steps trace the real script, because no configured tool observes network traffic. The defect steps spawn the real `sh spec/check.sh` in disposable copies of the checkout, one injected defect per copy. The small observer control shows that these steps accept a check that behaves as required and reject one that does not.

## Feasibility
- The lab commit's files over d2c9991: `sh spec/check.sh` passed in a scratch clone, its Go files hold no comment but the build tag, and `silencing.Compare` reported no added silence. (external session probe: exit 0, 19 s)
- A network namespace was refused on the Shape host, while strace traced the whole script and saw no traffic beyond loopback apart from UDP address lookups that send nothing. (external session probe: exit 0, 36 s)
- The final acceptance passed 7 of 7 scenarios on the lab files with the replaced project.yaml and failed 7 of 7 without spec/. (external session probe: 133 s for the passing run)
- One full run of the lab spec under strace failed in the `@BLD-8` screen scenario; 7 later runs under strace, 10 plain iterations of the whole suite and 60 runs of that scenario alone showed no failure. A recurrence is a fault to repair in `spec/`. (external session probe: intermittent)
- evidence: {"id":"defect-observer","kind":"observer","inputs":["features/steps/living-spec-checked-by-every-build__control/observer.js"],"observers":["features/steps/living-spec-checked-by-every-build__steps.js"],"checks":[{"name":"good","command":"node features/steps/living-spec-checked-by-every-build__control/observer.js good","exit":0,"output":"accepted\n"},{"name":"bad","command":"node features/steps/living-spec-checked-by-every-build__control/observer.js bad","exit":1,"output":"rejected\n"}]}
- evidence: {"id":"offline-observer","kind":"observer","inputs":["features/steps/living-spec-checked-by-every-build__control/observer.js"],"observers":["features/steps/living-spec-checked-by-every-build__steps.js"],"checks":[{"name":"good","command":"node features/steps/living-spec-checked-by-every-build__control/observer.js offline-good","exit":0,"output":"accepted\n"},{"name":"bad","command":"node features/steps/living-spec-checked-by-every-build__control/observer.js offline-bad","exit":1,"output":"rejected\n"}]}
