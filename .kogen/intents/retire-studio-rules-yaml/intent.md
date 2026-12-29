# Retire studio rules yaml

Slug: retire-studio-rules-yaml
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### retire-studio-rules-yaml

### Problem

Build still loads `.kogen/studio-rules.yaml` live via `rules.Load` at Build start (`build/build.go`, `build/studio_rules.go`), recovers its cache on resume (`build/resume.go`), appends a separate rule message to Builder and Review (`build/executor_external.go`, `build/host.go`), annotates review records (`build/host.go`), and writes `studio_rules` to `result.json` (`build/stop.go`), even though no repository uses that file and Studio knowledge is already pinned in `.kogen/local/knowledge/build.md` and `.kogen/local/knowledge/review.md`. Loading `.kogen/studio-rules.yaml` live at Build start lets a mid-attempt Studio rule edit replace the rules Shape used and sends a duplicate block to Review.

### Need

Retire `.kogen/studio-rules.yaml` reading and remove all use of `github.com/KogenAI/kogen-coordinator/rules` from this repository:

- Delete `build/studio_rules.go`, `build/studio_rules_test.go`, and `consumes/kogen-coordinator/rules_test.go`.
- Remove `State.StudioRules` from `build/core_state.go`, `Attempt.studio` and `loadStudioRules` from `build/build.go`, `recoverStudioRules` from `build/resume.go`, `b.studioMessage` appends from `build/executor_external.go`, `b.studioDiagnostic` and `b.annotateReview` calls from `build/host.go`, and `m["studio_rules"]` from `build/stop.go`.
- Update `consumes/README.md` to remove the `rules` mention and scoped Studio rule snapshot prose in the summary table and all `rules.*` inventory rows, and update `spec/README.md` to remove the live Studio rule server network fetches note.
- Add tests in `build/knowledge_test.go` using the package's injected stub or scripted `review.Reviewer` seam (because this repository's module dependencies still pin the prior `kogen-review` revision until the next release advances it) proving that when a checkout contains `.kogen/studio-rules.yaml` pointing at a loopback HTTP server returning HTTP 403 and `.kogen/local/knowledge/build.md` holds pinned rules `r1`:
  1. Fresh Build (native and external) and Build resume make zero HTTP requests to the loopback server and write no `.kogen/local/studio-rules` cache.
  2. Builder receives `r1` from `.kogen/local/knowledge/build.md` on fresh Build and Build resume, and `result.json` omits `studio_rules`.
  3. The `review.Input` built for Review (`reviewInput`) carries no Studio rule diagnostic message (so Review receives no duplicate or conflicting rule block from Build).

Unchanged: reading `.kogen/local/knowledge/build.md` into the Builder brief (`build/builder.go`) across native, external, request-Intent, usage-limit resume, and recovery runs; design-reference comparison; checkpointing; and all other Build, Resume, and Review routing behavior. Earlier Intents are history; `go build ./...`, `go vet ./...`, `go test ./...`, and `sh spec/check.sh` stay green.

### Acceptance

Each fails on main and passes after, run from the repository root.

1. One-time removal proof: `test ! -e build/studio_rules.go && test ! -e build/studio_rules_test.go && test ! -e consumes/kogen-coordinator/rules_test.go && ! grep -rn 'kogen-coordinator/rules' build/ consumes/ contract/ cmd/`
2. Documentation no longer lists package rules or Studio rule fetches: `! grep -q 'rules\.Load\|Studio rule snapshot' consumes/README.md && ! grep -q 'live Studio rule server network fetches' spec/README.md`
3. In `build` tests using an injected stub or scripted `review.Reviewer` on a checkout with `.kogen/studio-rules.yaml` pointing at a loopback HTTP server returning HTTP 403 and `.kogen/local/knowledge/build.md` holding `r1`, fresh Build and Build resume succeed with zero HTTP requests to the loopback server, create no `.kogen/local/studio-rules` cache, deliver `r1` from `build.md` to Builder, omit `studio_rules` from `result.json`, and pass no Studio rule diagnostic message in `review.Input.Evidence.Diagnostic`.
