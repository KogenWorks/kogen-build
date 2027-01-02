# kogen-build Living Specification

`kogen-build` implements Kogen's implementation workflow (`build`, `resume`, `recover`, native continuation and corrected-candidate adapters, and Problem20 reconstruction):

- `build` package: runs pre-flight custody and approval checks, builds the opening brief, runs builder rounds (native and external), verifies checks/acceptance/silencing/one-time proofs, drives independent review and verified commit, and handles resume, moved-base replay, continuation, correction, recovery, and Problem20 reconstruction.
- `cmd/kogen-build`: standalone developer CLI (`build`, `resume`, `prepare-continuation`, `reconstruct`, `reconstruction`) emitting one JSON envelope on stdout.

## Layout

- `spec/prose/` — topic specifications mapping every promised behavior:
  - `01-build-and-custody.md`
  - `02-resume-and-recovery.md`
  - `03-cli-and-reconstruction.md`
- `spec/features/` — 23 executable Gherkin scenarios one for every `@` ID in `spec/prose/`:
  - `01-build-and-custody.feature` (`@BLD-1` .. `@BLD-10`)
  - `02-resume-and-recovery.feature` (`@RES-1` .. `@RES-7`)
  - `03-cli-and-reconstruction.feature` (`@CLI-1` .. `@CLI-6`)
- `spec/cucumber/` — Gherkin features bound by `features/steps` and run with Cucumber by a Build that changes them.
- `spec/gherkin_test.go` and `spec/spec_test.go` — zero-dependency Go runner (`//go:build spec`, offline, parallel) executing all scenarios against `build` and a freshly built `cmd/kogen-build` binary.
- `spec/check.sh` — configured `spec` check entry point run on every Build.

## Running

```sh
sh spec/check.sh
```

`spec/check.sh` vets `./spec`, builds `cmd/kogen-build` and the `spec` test binary against the current tree into a temporary cache directory under `TMPDIR`, and runs all scenarios offline with `-test.count=1`.

## Why `spec/check.sh` runs no separate Quint model

`KogenWorks/kogen/spec/quint/` already maintains checked Quint models covering the Build lifecycle (`build.qnt`), protected-blocker recovery (`recovery.qnt`), run locking (`run_control.qnt`), and staged execution (`stages.qnt`), and this repository keeps living Quint models under `spec/quint/`. Adding a standalone Quint run inside `spec/check.sh` would duplicate that coverage, add multi-second startup overhead, and fail when checks run directly without `KOGEN_QUINT`. The stateful Build, custody, resume, recovery, and reconstruction invariants stated in `spec/prose/` are verified directly against the real package and binary by the Gherkin scenarios.

## Outside this spec

Live provider network calls, OS process signals (`SIGTERM`/`SIGKILL`), multi-process test sharding in `build/main_test.go`, and the external Studio replay harness (`replay.Execute`) are outside this offline spec.
