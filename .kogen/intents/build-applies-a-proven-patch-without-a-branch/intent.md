# Land a proven change from a patch, not a branch

Slug: build-applies-a-proven-patch-without-a-branch
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Land a proven change from a patch, not a branch

Slug: build-applies-a-proven-patch-without-a-branch

### Problem
To land a change that is already proven, a `kogen-commit` block has to name a branch on `origin`. Whoever proved the change must be allowed to push to the product repository and has to push a branch there. Nothing removes that branch after the change lands: on 30 Dec 2026 the repositories of one owner held more than a hundred `lab/` branches, and their owner asked who made them and why changes are pushed like that. A customer who does not want extra branches in their repository, or a helper without push rights, cannot use this route at all.

### Need
A person with a proven change puts it into the checkout as one patch file (the text `git diff --binary` or `git format-patch` writes for that one change) and names the file and a root tree hash in the request's `kogen-commit` block, where the branch name stood. The hash is that of HEAD's tree with only the patch applied, as today it is the tree of the named commit. Build then works as it does today for a named branch: no builder model, the same checks and Review, one signed commit landed, and Review and the checks may not edit the applied change. No branch is created, fetched or needed anywhere.

The patch file is how the change travels and is not part of it: the landed commit holds the change and the Intent files Build commits today, never the patch file. After a landing Build removes the patch file from the checkout; after any refusal it stays. It may be a provided file (the way stored files of a queued item arrive) or simply an untracked file the person placed in the checkout; in both cases Build does not count the named patch file as an unexpected change in the checkout.

Build refuses, and commits nothing, when the file is missing, does not apply to the current HEAD, or gives a different tree from the one named. Each refusal says which of the three it is and what to do, and leaves the checkout as it was. The repository's own spec says what Build now does.

The branch form is removed, not kept beside the new one. A block that still names a branch is simply a block naming a file that is not there: the missing-file refusal names it and says to name a patch file.

All other refusals and guards of this route stay as they are today.

### Acceptance
1. In a repository whose `origin` has only `main`, a request whose `kogen-commit` block names a patch file in the checkout and the right tree hash is built from its approved Intent; one commit lands that holds the change and the Intent files, not the patch file, and the patch file is no longer in the checkout.
2. In that run no builder model is started and no branch is created or fetched.
3. The same request with a patch that does not apply to HEAD ends with a refusal saying the patch does not apply, and nothing is committed.
4. The same request with a wrong tree hash ends with a refusal naming both hashes, and nothing is committed.
5. The same request when the block names a file that is not in the checkout, which includes a branch name such as `lab/change`, ends with a refusal that names it and says to name a patch file, and nothing is committed.
6. After any of the refusals in 3 and 4 the patch file is still in the checkout and no tracked file has changed.
