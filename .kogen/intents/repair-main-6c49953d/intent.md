# Keep build tests within the default timeout

Slug: repair-main-6c49953d
Model: not applicable — test run time has no meaningful state
Acceptance:
- .kogen/intents/repair-main-6c49953d/acceptance.feature
- features/steps/repair-main-6c49953d__steps.js

Commit `6c49953dcae6a003a394dc3ce3aa57f337999b6c` on `KogenWorks/kogen-build` `main` fails declared checks:

- `GOFLAGS=-trimpath go test ./...` (failed):
```
iver	[no test files]
?   	github.com/KogenAI/kogen-build/features/steps/diagnostic-refusal-names-invalid-field__driver	[no test files]
?   	github.com/KogenAI/kogen-build/features/steps/refusals-name-their-limit__driver	[no test files]
?   	github.com/KogenAI/kogen-build/features/steps/stop-committing-intent-dir__driver	[no test files]
ok  	github.com/KogenAI/kogen-build/replay	2.073s
FAIL

exit 1
```

Repair the repository so every declared check passes on `main`.

Diagnosis: the quoted tail hides the failure. `github.com/KogenAI/kogen-build/build` ran past Go's default 10-minute timeout (`panic: test timed out after 10m0s`) on a loaded 2-CPU host. No assertion failed. The same package takes about 230 s there when less loaded, and took 713 s under `-timeout 40m` in the same main check. `TestMain` splits that package into processes only from six CPUs, so on two CPUs it runs as one process. `go test` kills a test binary one minute after its own default timeout, whatever `TestMain` sets.

The review allowance tests were running when the timeout struck. Acceptance finds whichever package holds them.

## Decisions
- Repair so every declared check passes on `main`, including `GOFLAGS=-trimpath go test ./...` exactly as written, with no -timeout flag or other change to the command (decision: D1, round 1) (constraint: Do not skip, exclude, tag out or delete tests or assertions to gain time) (constraint: Do not change .kogen/project.yaml) (evidence: README.md; Makefile; .kogen/project.yaml) (source: request)
- Gate the change on the CPU time of the existing TestKReviewRetrySeparateAllowances family, at most 6.0 CPU seconds with both named cases passing (decision: D3, round 1) (evidence: build/k_reviewretry_decrel_test.go) (assumption: The 6.0 s bound is the Shaper's choice. One run at Shape time used about 8.5 CPU seconds on this 2-CPU host; the bound does not by itself prove the whole suite's margin.) (source: request)
- The failure to remove is `GOFLAGS=-trimpath go test ./...` failing; how the repair makes it pass is open to the Build, including moving tests into further packages (decision: D4, round 1) (evidence: build/main_test.go; README.md) (assumption: The D3 gate, a Shaper's choice, still asks the review allowance family to cost less CPU wherever it lives.) (revises: D2 because it fixed the repair to lowering CPU cost within one package, which the request does not ask; this round read build/main_test.go) (source: request)

## Source comparison
- addressed: commit, repository, branch, command and output tail from the request are quoted above.
- addressed: "every declared check passes" is D1; the configured checks and the unchanged command must stay green.

## Tests
- The repository keeps every behavior its tests cover: the existing Go tests pass with their assertions unchanged (existing)
- The review allowance family runs within its CPU bound: acceptance.feature (scenario)

## Feasibility
- none
