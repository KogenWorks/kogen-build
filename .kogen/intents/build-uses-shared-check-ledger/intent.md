# Build uses shared check ledger

Slug: build-uses-shared-check-ledger
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### build-uses-shared-check-ledger

### Problem

`kogen-build` maintains its own duplicate host check ledger outside `$HOME/.cache` in `build/checkreuse.go` and `build/hostledger.go`, separate from `kogen-verification`'s shared host check ledger under `$HOME/.cache/kogen/check-ledger`. Because Shape writes to the shared ledger and Build reads a different path with duplicated key/environment logic, Build's baseline re-runs every check that Shape just passed on the identical tree. Also, `recordBaseline` in `build/baseline.go` only guards `baseline_reuse_receipt` and `findBase` against `KOGEN_BASELINE_REUSE=off`, omitting the guard on the direct `hostLedgerFind` call.

### Need

Update `go.mod` and `go.sum` to use the landed `kogen-verification` revision providing `verify.HostCheckLedger*`, `verify.CheckKey`, `verify.CommandEnv`, `verify.ToolchainIdentity`, `verify.CheckEnvironment`, and `verify.Tools.Env`, and delete the duplicated ledger code in `kogen-build`:

- In `build/checkreuse.go`, delegate `checkKey`, `toolEnv`, `commandEnv`, `toolchainIdentity`, and `checkEnvironment` directly to `verify.CheckKey`, `verify.Tools.Env`, `verify.CommandEnv`, `verify.ToolchainIdentity`, and `verify.CheckEnvironment`, deleting the duplicated local implementations.
- In `build/hostledger.go`, delegate `hostLedgerPath`, `hostLedgerFind`, and `hostLedgerWrite` to `verify.HostCheckLedgerPath`, `verify.HostCheckLedgerFind`, and `verify.HostCheckLedgerWrite`, preserving `ownIntentPaths`, `readsOwnIntent`, and `hostBaseFinder`.
- In `build/baseline.go`, guard the direct `hostLedgerFind` check in `recordBaseline` with `b.s.Getenv("KOGEN_BASELINE_REUSE") != "off"` so disabling baseline reuse disables every baseline reuse path consistently.
- Add `build/shared_ledger_test.go` proving `recordBaseline` reuses a Shape-written record from `$HOME/.cache/kogen/check-ledger/...` (written with `KOGEN_SHAPE_REQUEST_INTENT=1`) with zero re-executions and a `check_reuse` event, skips the ledger when `KOGEN_BASELINE_REUSE=off`, and catches a planted source fault.

- Give the consumer test in `consumes/kogen-verification/verify_test.go` its own `HOME`, because the pinned revision remembers passed models on the host.

Unchanged: per-Build `CheckResults` reuse, `baseline_reuse_receipt` behavior, `hostBaseFinder` reuse across previous landed trees excluding own-Intent files, and `check_reuse` event fields.

```kogen-commit
lab/build-uses-shared-check-ledger b8341a2a68a4dd7947860d8c28fd456fc723861c
```

### Acceptance

1. Build baseline and verification passes reuse passing checks written by Shape to `$HOME/.cache/kogen/check-ledger/...` on the same tree, command, tools, and environment (including when Shape ran with `KOGEN_SHAPE_REQUEST_INTENT=1`), emitting `check_reuse` with zero re-executions.
2. Any change to tree, command, tools, `PATH` entries, lockfiles, or real environment variables misses the ledger and runs the check, catching planted faults; setting `KOGEN_BASELINE_REUSE=off` skips host ledger lookup in `recordBaseline`.
3. Duplicated toolchain/environment/atomic-write ledger code is removed from `build/checkreuse.go` and `build/hostledger.go`.
4. `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...`, and `sh spec/check.sh` pass.
