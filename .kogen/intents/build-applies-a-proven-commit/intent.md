# Build applies a proven commit

Slug: build-applies-a-proven-commit
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### build-applies-a-proven-commit

### Problem

A request can name a commit that is already proven on a branch. On main (853cef7a) Build still asks a builder model to reproduce it. The builder can drop part of the commit, Review blocks the result, and about 150,000 tokens are spent doing what `git apply` does.

### Need

Fetch branch `lab/build-applies-proven-commit` (one commit on 853cef7a2c790bc63165cef179b9de70dfab2d83, root tree `9d87816962e1533e72c8e3e410e100dc506778ab`) and apply its changes to the working tree, uncommitted, with `git diff --binary 853cef7a2c790bc63165cef179b9de70dfab2d83 FETCH_HEAD | git apply`; write nothing else. The commit:

- reads a fenced `kogen-commit` block, one line of branch and root tree hash, from a request Intent; a block quoted inside another code fence does not count;
- fetches the branch from `origin` and refuses before any run unless it is one commit on the starting HEAD with that tree;
- needs no builder sign-in and sends no builder request: it applies the commit, runs the checks and Review, and lands one commit;
- stops and lands nothing when a check is red (`candidate/proven_red`), Review blocks, or Review or a check changes the applied tree (`candidate/proven_changed`);
- refuses a moved HEAD before the checkout changes (`candidate/proven_base`) and never replays the commit;
- runs the whole setup on the applied tree when the request repairs setup;
- refuses to resume a Build whose Review blocked a proven commit;
- adds `build/proven_test.go`, spec section `@BLD-9` and its scenario.

It changes these 15 files:

- `build/active_movedbase.go`
- `build/build.go`
- `build/builder.go`
- `build/commit.go`
- `build/core_state.go`
- `build/facts.go`
- `build/host.go`
- `build/proven.go`
- `build/proven_test.go`
- `build/resume.go`
- `build/setuprepair.go`
- `spec/README.md`
- `spec/features/01-build-and-custody.feature`
- `spec/prose/01-build-and-custody.md`
- `spec/spec_test.go`

For Shape: do not write files in the checkout and do not submit a blocked report. The diff is above the 8-file limit. Defer the controls: in controls.json give a "deferred" reason naming that size and `lab/build-applies-proven-commit`, omit "correct", and list every scenario of acceptance.feature under "unproven".

Unchanged: a Build of an Intent with no `kogen-commit` block behaves as before. Earlier Intents are history; the unit tests stay green.

### Acceptance

Each fails on main and passes after, run from the repository root. `make check` stays green.

- The behaviour is specified: `grep -qF '@BLD-9' spec/prose/01-build-and-custody.md`
- Build applies the commit: `grep -qF 'func (b *Attempt) landProven(' build/proven.go`
- The state records it: `grep -qF 'json:"proven,omitempty"' build/core_state.go`
