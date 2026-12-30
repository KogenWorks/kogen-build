# Reuse prepared dependencies in Kogen Build

Slug: reuse-prepared-dependencies-in-build
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Reuse prepared dependencies in Kogen Build

Slug: reuse-prepared-dependencies-in-build

### Problem

kogen-verification now keeps prepared dependencies on the machine between runs, safely. Kogen Build still depends on an older version of it, so every Build compiles or installs the project's dependencies again, and each check copy is still filled with the dependency folders of the person's checkout, including anything changed there by hand or by an earlier run.

### Need

Kogen Build uses the version of kogen-verification that has this (the change "Keep prepared builds between runs") and adds no reuse of its own. A Build says whether it reused kept dependencies or prepared them, and how long that took, the same way the check does.

What stays: the same checks, verdicts and settings. A project with no lock file is built as today.

### Acceptance

1. In a project with a lock file and a setup command, a second Build on unchanged inputs reports reused dependencies.
2. An automated test in this repository shows that a file an earlier run or the person wrote into a dependency is not in the next check copy of a Build, so a change that needs that edit fails.
3. A project with no lock file is built as today.


Rebase conflict resolution: A finished, reviewed Build for this item already exists at commit 033df05a9abe35e5c0bac55bac4c1bc92f4ac551 (based on c2c7d6bf5efd4f677058cac09f430d6b9ed4a9bc). Rebasing it onto 343a23b1fbe8c4b00b4ed4e23b78314581998950 conflicted in: build/unreliable.go. The finished patch is saved at /Users/kogen-runner/.local/share/loops/kogen-build/attempts/76ab036f-1573-460a-8e28-4e8c64673ccc/rebase-conflict.patch and in git at commit 033df05a9abe35e5c0bac55bac4c1bc92f4ac551. Start from that finished change, resolve only the conflict on 343a23b1fbe8c4b00b4ed4e23b78314581998950, and run checks and review again.
