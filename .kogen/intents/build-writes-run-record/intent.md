# Write run records in Build, Resume and Recover

Slug: build-writes-run-record
Model: not applicable — writing the append-only run record under `.kogen/local/records/` records existing Build, Resume and Recover observations without changing persisted Build state, checkpoint version 4, or state-machine transitions.
Acceptance:
- .kogen/intents/build-writes-run-record/acceptance.feature
- features/steps/build-writes-run-record__steps.js
- features/steps/build-writes-run-record__driver/witness_test.go.txt

Build, Resume and Recover write Kogen's run record (`github.com/KogenAI/kogen-coordinator/record`, `run-record-contract`) to `.kogen/local/records/<id>.ndjson` using the Build id as run id, while leaving all existing Build outputs and records unchanged.

Update `go.mod` and `go.sum` to pin the four landed prerequisite component versions (`kogen-coordinator` `eb4dee2db5a42748d175f452b25ce7a64de59cfb`, `kogen-verification` `1774a250ef621b1464219ea542b6e4b132af8e92`, `kogen-executor` `3559c334b6c8a89381ff6f662c3ee7274b8317b3`, `kogen-review` `f3dda0dd93cf3944b8168391da1ce0596271a438`) and keep `consumes/` suites aligned with them.

When a Build, Resume or Recover run starts, open the run record with `record.Open`:
- `Run`: the Build id.
- `Command`: `build` for Build, `resume` for Resume and Recover.
- `Intent`, `Parent`, `Root`, `HEAD`: from the Build's existing lineage and start commit.
- `Lineup`: from the configured model roles (`cfg.Models`), with each role's executor name and version, model, and effort.
- `KogenVersion`: from a new `KogenVersion` input field on `build.Input`, `build.ResumeInput` (or embedded `build.Deps`), and `build.RecoverInput` that the calling program (including `cmd/kogen-build`) sets.

`Run.Event` (`build/core_run.go`) appends every event unchanged to the open run record while keeping `log.jsonl` byte for byte as today.

Emit the contract's standard events:
- `model_turn`: for every build and review request — native from the `request` event (`write` from `cache_write`, `nil` when absent), external from `executor_round` — so `run_end` `usage` for `build` and `review` adds up to `usage` of `result.json` in `input`, `cached`, `output` and `reasoning`.
- `tool_use`: for every native tool call with `status` (`ok`, `failed` or `refused`, matching the verdict computed for the progress line, distinguishing `refused` from `failed`) and `elapsed_ms` measured around the call, and for every external `executor_tool`.
- `check_run`: for every check in the baseline and in each verification pass, with `source` `run` when executed, `reused` when `check_reuse` (or baseline reuse receipt) applies, and `skipped` when `check_plan` skips it.
- `round`: for each builder round (`n`, `wall_ms`, `gates` for the checks of that pass and their result, and `feedback`). For repair rounds (round 2 onward), store the exact feedback text sent to the builder using `Writer.File` under `.kogen/local/records/<id>/` and reference its checkout-relative path and SHA-256 in the `round` event's `feedback` field so its bytes match the feedback text in the next request's input.
- `wait`: of `kind` `backoff` from executor round-retry events, `limit` when a round stops on `builder_usage_limit`, and `parked` at the start of a resume (measuring wall milliseconds since the parent run record's last line).
- `allowance`: from the utilization figure an executor reports with its rate-limit information, named by its limit type.

On every ending that reaches `result.json`, record candidate `changes` (files and lines added and deleted of the candidate against the start tree) and call `Close` with:
- `Outcome`: matching `result.json`'s `outcome`.
- `ErrorClass`: from `terminal_stop.reason` (`category` and `kind` joined by `/`).
- `FailedStage`: from `terminal_stop.phase`.
- `FirstError`: from the first blocker or error line (single line, without the checkout path).

Unchanged: `log.jsonl`, `result.json`, facts, `checkpoint.json` (version 4), `review-<n>.json`, progress lines, exit codes, and the usage and export commands.

## Proof size
- `features/steps/build-writes-run-record__driver/witness_test.go.txt` is used because observing `build.Build` and `build.Resume` with the package's scripted provider (`fakeProvider`), stub reviewer (`approveWithoutReview`) and temporary Git repository (`newEnv`) while inspecting `.kogen/local/records/<id>.ndjson`, sidecar feedback files, `result.json` and second-round request inputs requires a Go `-overlay` witness in `package build`; no existing Cucumber step in this repository exercises `build.Build` and `build.Resume` for `.kogen/local/records/`.

## Decisions
- Pin the four landed prerequisite modules and open the run record in Build, Resume and Recover with the Build id, lineage, lineup and KogenVersion input field (decision: D1, round 1) (constraint: Update go.mod and go.sum to pin the four landed prerequisite component commits (kogen-coordinator eb4dee2db5a42748d175f452b25ce7a64de59cfb, kogen-verification 1774a250ef621b1464219ea542b6e4b132af8e92, kogen-executor 3559c334b6c8a89381ff6f662c3ee7274b8317b3, kogen-review f3dda0dd93cf3944b8168391da1ce0596271a438) and keep consumes/ suites green with them.) (constraint: Open the run record via github.com/KogenAI/kogen-coordinator/record with the Build id as run id, command build for Build and resume for Resume and Recover, intent, parent and root from existing lineage, lineup from configured roles with executor name and version, and KogenVersion from a new input field set by the program.) (evidence: go.mod; build/build.go; build/resume.go; build/recover.go; cmd/kogen-build/main.go; consumes/README.md) (assumption: kogen-coordinator/record validates command against shape, refine, revise, approve, build, resume, recheck and init, so Recover uses command resume while carrying the existing Build id and lineage.) (source: request)
- Forward Run.Event to the run record unchanged and emit all standard run-record events and sidecar feedback files (decision: D2, round 1) (constraint: Run.Event appends every event unchanged to the open run record while keeping log.jsonl byte for byte unchanged.) (constraint: Emit validated standard events: model_turn for each native request (write from cache_write) and external executor_round; tool_use for each native tool call (status ok, refused or failed and elapsed_ms measured around the call) and external executor_tool; check_run for every baseline and pass check with source run, reused (check_reuse) or skipped (check_plan); round for each builder round with gates and sidecar feedback stored via Writer.File matching what the builder received; wait for backoff (executor round-retry), limit (builder_usage_limit) and parked (resume elapsed time since parent last record line); allowance from executor rate-limit utilization named by limit type.) (evidence: build/core_run.go; build/build.go; build/builder.go; build/executor_native.go; build/executor_external.go; build/baseline.go; build/checkreuse.go; build/checkapplicability.go; build/goal.go; build/host.go; build/records.go) (source: request)
- Close the run record on every ending that writes result.json, record candidate diff changes, and preserve all existing Build artifacts and outputs unchanged (decision: D3, round 1) (constraint: Call Close on every ending that writes result.json with outcome from result.json, error_class from terminal_stop.reason category and kind joined by a slash, failed_stage from terminal_stop.phase, and first_error from the first blocker or error line without the checkout path.) (constraint: Record changes (files and lines added and deleted of the candidate against the start tree) before Close.) (constraint: Keep log.jsonl, result.json, facts, checkpoint.json (version 4), review-<n>.json, progress lines, exit codes, and the usage and export commands unchanged.) (evidence: build/stop.go; build/commit.go; build/hooks.go; build/route.go) (assumption: In kogen-coordinator@eb4dee2db5a4, record.Outcome has Outcome, ErrorClass, FailedStage and FirstError without a Changes field, so candidate changes (files and lines added and deleted against start tree) are emitted as a changes event immediately before Close.) (source: request)

## Source comparison
- Addressed: pinning the four landed prerequisite commits (`kogen-coordinator`, `kogen-verification`, `kogen-executor`, `kogen-review`) and opening `run-record-contract` in Build, Resume and Recover with Build id, `command` (`build` or `resume`), `intent`, `parent`, `root`, `lineup` (roles with executor name and version), and `KogenVersion` from a new input field; source Request Depends-on, Landed prerequisites, Need 1; contract prose, D1, Scenarios 1 and 7.
- Addressed: forwarding `Run.Event` unchanged to the run record while keeping `log.jsonl` byte for byte unchanged; source Request Need 2; contract prose, D2.
- Addressed: standard events `model_turn` (native `request` with `cache_write` -> `write`, external `executor_round`), `tool_use` (native with `status` ok/failed/refused and `elapsed_ms`, external `executor_tool`), `check_run` (baseline and pass checks with `source` run/reused/skipped), `round` (with `gates` and sidecar `feedback` stored via `File` matching builder input), `wait` (`backoff`, `limit`, `parked`), and `allowance` (utilization by limit type); source Request Need 3, Acceptance 1-5, 7; contract prose, D2, Scenarios 1-5 and 7.
- Addressed: `Close` on every ending reaching `result.json` with `outcome`, `error_class` (`category/kind` from `terminal_stop.reason`), `failed_stage` (from `phase`), `first_error` (single line without checkout path), and candidate `changes` (files and lines added/deleted against start tree); source Request Need 4, Acceptance 6; contract prose, D3, Scenario 6.
- Addressed: preserving `log.jsonl`, `result.json`, facts, `checkpoint.json` (version 4), `review-<n>.json`, progress lines, exit codes, and usage/export commands unchanged; no earlier scenario is made false because no file under `features/steps/` lists `.kogen/local/` entries other than `runs/<id>/` (`readdirSync`, `ReadDir` across `features/` and `.kogen/intents`; `k-build-round-limit-outcome__steps.js` lists `.kogen/local/runs` only); source Request Need 5, Earlier scenarios; contract prose, D3.

## Tests
- One-round landed Build writes run_start and run_end with outcome landed and rounds count: Go integration test in build and acceptance scenario (scenario)
- Run record usage totals for build and review add up to result.json usage in input, cached, output and reasoning: Go integration test in build and acceptance scenario (scenario)
- Native and external tool calls emit tool_use with status ok, refused or failed and elapsed_ms and fold failed counts into run_end: Go integration test in build and acceptance scenario (scenario)
- Baseline and verification pass checks emit check_run with source run, reused or skipped: Go integration test in build and acceptance scenario (scenario)
- Repair round stores builder feedback in a sidecar file under the run records directory matching the second request input and sha256: Go integration test in build and acceptance scenario (scenario)
- Stopped Build closes run_end with outcome and error_class matching result.json and a single-line first_error without the checkout path: Go integration test in build and acceptance scenario (scenario)
- Resume opens run_start with parent set to the stopped Build id and emits a parked wait event: Go integration test in build and acceptance scenario (scenario)
- External executor round-retry backoff wait, usage-limit wait, allowance utilization, Recover run record, candidate changes and unchanged log.jsonl/result.json/checkpoint behavior: focused integration tests in build (integration)

## Feasibility
- none
