# Reuse baseline check results on the same tree

Slug: kogen-build-reuse-baseline-check-same-tree
Model: not applicable — the check ledger and its keys are unchanged; only which passes consult it changes
Acceptance:
- .kogen/intents/kogen-build-reuse-baseline-check-same-tree/acceptance.feature
- features/steps/kogen-build-reuse-baseline-check-same-tree__steps.js
- features/steps/kogen-build-reuse-baseline-check-same-tree__driver/driver_test.go.txt

The request: at `build/build.go:502`, `build startup` calls `recordBaseline(ctx)` cold on new tree SHAs, and downstream verify/recheck steps rerun the full check suite (such as `factory`'s `unittest` check) for the exact same tree SHA.

Ordinary verification passes already reuse a passed baseline check through the check ledger (`verifyReusing` in `build/checkreuse.go`). A pass of an Intent with allowed protected edits skips that ledger in `build/build.go` and runs every configured check again. This change makes those passes use the ledger, so a check that passed on a tree is not run on that tree again. An Intent allowed to edit `.kogen/project.yaml` is left as it is.

Two things must not be lost when those passes start using the ledger:
- every configured check is still required, with no applicability-policy skipping added to them;
- a result verification adds under a name that is not a configured check (`protected-edit-integrity`) stays in the pass, with its output, so the builder is still told why a protected edit was refused.

This item replaces `kogen` item `bdb2ce5e-9dfb-4465-b643-0657fd444416` (`kogen-reuse-baseline-check-same-tree`), which failed `shape` in `KogenWorks/kogen` with `shape/protected_conflict: required edits touch protected files: cli/go.mod, cli/go.sum`, because `build/build.go` lives in `kogen-build`.

## Decisions
- A check that passed on a tree, in the baseline or an earlier pass, is not run again on that tree by a pass of an Intent with allowed protected edits; ordinary passes already do this and stay as they are (decision: D1, round 1) (evidence: build/build.go; build/checkreuse.go) (source: request)
- Only a passing result on the identical tree, command and environment satisfies a verification pass; a failed baseline result runs again, and a result the baseline borrows from another tree or a receipt stays baseline evidence only (decision: D2, round 1) (evidence: build/checkreuse.go; build/baseline.go; build/hostledger.go) (source: request)
- An Intent allowed to edit .kogen/project.yaml keeps running every check without ledger reuse, because its candidate can change the checks themselves (decision: D3, round 1) (evidence: build/protected_edits.go) (source: request)
- Passes with allowed protected edits still require every configured check and keep verification's non-configured results such as protected-edit-integrity (decision: D4, round 1) (evidence: build/checkreuse.go; build/checkapplicability.go) (source: request)
- The pure-removal pass is unchanged, since it runs only while the checkout has no scenarios and such a pass does not land (decision: D5, round 1) (evidence: build/build.go; build/oneproofs.go) (assumption: a scratch Build observed that pass stay unmet for missing acceptance scenarios; other pure-removal shapes were not tried) (source: request)
- The baseline itself is unchanged and still runs its checks on a tree that has no reusable result (decision: D6, round 1) (evidence: build/baseline.go) (source: request)

## Source comparison
- addressed: downstream verify steps rerunning checks for the exact same tree SHA; request Problem; Decisions D1 and D4 and acceptance.feature.
- addressed: `recordBaseline(ctx)` running cold on new tree SHAs at `build/build.go:502`; request Problem; Decision D6, a new tree has no result to reuse.
- omitted: the ~737s cost and `unittest` parallelization on `factory`; request Problem; background, no change in this repository parallelizes a check.
- superseded: `kogen` item `bdb2ce5e-9dfb-4465-b643-0657fd444416` and its protected conflict on `cli/go.mod, cli/go.sum`; request Note; this change touches `build/` in `kogen-build` only.

## Tests
- a pass with allowed protected edits reuses a check passed on the same tree and runs it on a changed tree: add a test to build/protected_edits_test.go (integration)
- such a pass keeps the protected-edit-integrity result and its output: add a test to build/protected_edits_test.go (integration)
- an Intent allowed to edit the configuration behaves as before: build/protected_edits_test.go (existing)
- ordinary passes reuse as before: build/checkreuse_test.go (existing)

## Proof size
No existing step can run a Build against a scripted provider, and the `kogen-build` program has no option to script one. The driver therefore reuses the test harness of package `build` (`reuseEnv`, `allowProtected`, `prose` and the fake provider), compiled in through `go test -overlay`. It is stored as `.go.txt` so that `go build`, `go vet` and `go test ./...` do not compile it. Keep those helpers working under their names.

## Feasibility
- On the unchanged tree the driver's unchanged-tree Build ran the configured check 2 times and the scenario failed on that step. (probe 1: cucumber on a scratch copy, 1 failed step, 13 s)
- With a scratch correct implementation the scenario passed, and the existing ledger and protected-edit tests passed. (probe 2: cucumber 13 s; go test -run 'Protected|Refuses|CheckReuse|Gate|Account|Reuse' ./build, exit 0, 116 s)
- Dropping the non-configured results, or reusing across trees, each failed its named step. (probe 3: cucumber, 1 failed step each)
