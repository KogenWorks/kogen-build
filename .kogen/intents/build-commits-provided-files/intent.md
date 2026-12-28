# Build commits provided files

Slug: build-commits-provided-files
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### build-commits-provided-files

### Problem

A Build starts only from a tree whose changes belong to an Intent. On main (3842af4) a binary file a request needs (say `public/og.png`), written into the checkout before Shape, stops the Build as `environment/dirty_tree`, so someone has to commit it outside a Build first. That commit stays on the branch even when the Build fails.

### Need

Fetch branch `lab/build-carries-provided-files` (one commit on 3842af4, root tree `3806bb91bac382efb4d8bfdbf9c58bf28296b38d`) and apply its changes to the working tree, uncommitted, with `git diff --binary 3842af4 FETCH_HEAD | git apply`; write nothing else. The commit:

- reads the list `kogen-provided/SLUG.json` in the Git directory, an object of repository paths and SHA-256 sums;
- lets the Build start with exactly those files uncommitted and commits them in its one Build commit;
- guards them like the baseline, so a builder edit is restored once and then ends the Build;
- refuses with `environment/provided_files` before any model when a listed file is missing or differs, is reached through a symlink, or a listed path is not clean and relative, has a backslash or control character, or is inside a Git or Kogen folder at any depth;
- records the list in the Build state, updates the spec prose and adds `build/provided_test.go`.

It changes these 6 files:

- `build/build.go`
- `build/core_state.go`
- `build/provided.go`
- `build/provided_test.go`
- `build/screen.go`
- `spec/prose/01-build-and-custody.md`

Unchanged: a Build with no list behaves as before; every other changed path is still `environment/dirty_tree`; Shape, resume of an existing run and the checkpoint of a Build without a list keep their bytes. Earlier Intents are history; the unit tests stay green.

### Acceptance

Each fails on main and passes after, run from the repository root. `make check` stays green.

- The refusal is documented: `grep -qF 'environment/provided_files' spec/prose/01-build-and-custody.md`
- The Build reads the list: `grep -qF '"kogen-provided"' build/provided.go`
- The state records it: `grep -qF 'json:"provided,omitempty"' build/core_state.go`
