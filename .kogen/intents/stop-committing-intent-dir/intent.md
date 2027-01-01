# Stop committing .kogen/intents/<slug>/ files

Slug: stop-committing-intent-dir
Model: not applicable — stateless commit-tree filter that removes the intent directory at commit time
Acceptance:
- .kogen/intents/stop-committing-intent-dir/acceptance.feature
- features/steps/stop-committing-intent-dir__steps.js
- features/steps/stop-committing-intent-dir__driver/main.go

Ensure `kogen-build` (and its integration with `kogen-coordinator` and `kogen-review`) does not stage or commit `.kogen/intents/<slug>/` files into product repository commits, while still reading intent and acceptance files from the checkout or workspace as needed for verification and review.

In `build/snapshot.go`, add `treeWithoutIntentDir(repo *git.Repo, tree, slug string) (string, error)` using a private `GIT_INDEX_FILE` (`read-tree`, `rm -r --cached --ignore-unmatch -- <intentDir>`, `write-tree`) so the user's index and working tree are untouched. In `build/commit.go`, compute `commitTree` from `pass.Tree` with `treeWithoutIntentDir(b.repo, pass.Tree, b.Slug)`, compare `alreadyPresent := commitTree == headTree`, log `commitTree` in the `commit` event, and pass `Tree: commitTree` to `b.repo.Commit`. Keep `pass.Tree` in `b.Excluded`, verification, review, drift checks, and `StageCommit`/`StageCommitFailed` checkpoints so verification and review continue to read `.kogen/intents/<slug>/`. Update already-landed provenance checks in `build/resume.go` and `build/custody.go` to compare the commit tree against `treeWithoutIntentDir(repo, b.LastPass.Tree, b.Slug)` (and `st.LastPass.Tree`, `st.Slug`).

Update `build/commit_test.go` (`TestOtherIntentsStayOutOfTheCandidateAndTheCommit`) to assert that `.kogen/intents/fixture` is absent from `HEAD` and still exists on disk. Update existing tests that assert `HEAD^{tree}` equals the raw verified/reviewed tree (`build/commit_failed_resume_test.go`, `build/design_comparison_test.go`, `build/history_test.go`, `build/k_reviewretry2_test.go`, `build/k_reviewretry_test.go`, `build/movedbase_resume_test.go`, `build/resume_index_test.go`, `build/review_test.go`, `build/standalone_test.go`) to compare against the tree without `.kogen/intents/<slug>/`.

## Proof size
A small Go driver (`features/steps/stop-committing-intent-dir__driver/main.go`) is needed because no existing step runs an end-to-end `build.Build` with real `kogen-coordinator` routing, `kogen-review` independent review, and `build.Resume` against a temporary product repository and inspects `HEAD`'s tree and working-tree files.

## Decisions
- Strip .kogen/intents/<slug>/ from pass.Tree only at commit time using a private git index helper treeWithoutIntentDir in build/snapshot.go, and pass the stripped commitTree to b.repo.Commit in build/commit.go. (constraint: Do not add .kogen/intents/<slug>/ to b.Excluded during verification or review, because kogen-verification reads acceptance and model files from the materialized candidate tree.) (constraint: Keep pass.Tree unchanged for verification, review, drift checks, and StageCommit/StageCommitFailed checkpoints.) (evidence: build/snapshot.go; build/commit.go; build/build.go; consumes/kogen-verification/verify_test.go) (source: request)
- Update already-landed provenance checks in build/resume.go and build/custody.go to expect the intent-directory-stripped tree, and compare commitTree == headTree for already_present in build/commit.go. (constraint: Compare landed commit trees against treeWithoutIntentDir(repo, lastPassTree, slug) instead of raw LastPass.Tree.) (evidence: build/resume.go; build/custody.go; build/commit.go) (source: request)
- Address kogen-coordinator and kogen-review integration inside kogen-build only, because go.mod pins both as external modules and build/commit.go is the sole caller of git.Repo.Commit. (constraint: Update the assertion in build/commit_test.go and tree-equality assertions in existing build tests that compare HEAD^{tree} to raw pass.Tree/review tree to compare against the commit tree without .kogen/intents/<slug>/.) (evidence: go.mod; consumes/kogen-coordinator/git_commit_test.go; consumes/kogen-review/native_test.go; build/commit_test.go) (source: request)
- Strip .kogen/intents/<slug>/ from pass.Tree only at commit time using a private git index helper treeWithoutIntentDir in build/snapshot.go, and pass the stripped commitTree to b.repo.Commit in build/commit.go. (decision: D1, round 1) (constraint: Do not add .kogen/intents/<slug>/ to b.Excluded during verification or review, because kogen-verification reads acceptance and model files from the materialized candidate tree.) (constraint: Keep pass.Tree unchanged for verification, review, drift checks, and StageCommit/StageCommitFailed checkpoints.) (evidence: build/snapshot.go; build/commit.go; build/build.go; consumes/kogen-verification/verify_test.go) (source: request)
- Update already-landed provenance checks in build/resume.go and build/custody.go to expect the intent-directory-stripped tree, and compare commitTree == headTree for already_present in build/commit.go. (decision: D2, round 1) (constraint: Compare landed commit trees against treeWithoutIntentDir(repo, lastPassTree, slug) instead of raw LastPass.Tree.) (evidence: build/resume.go; build/custody.go; build/commit.go) (source: request)
- Address kogen-coordinator and kogen-review integration inside kogen-build only, because go.mod pins both as external modules and build/commit.go is the sole caller of git.Repo.Commit. (decision: D3, round 1) (constraint: Update the assertion in build/commit_test.go and tree-equality assertions in existing build tests that compare HEAD^{tree} to raw pass.Tree/review tree to compare against the commit tree without .kogen/intents/<slug>/.) (evidence: go.mod; consumes/kogen-coordinator/git_commit_test.go; consumes/kogen-review/native_test.go; build/commit_test.go) (source: request)

## Source comparison
- addressed: `.kogen/intents/<slug>/` excluded from product repository commits while remaining readable on disk for verification and review; source request; contract Decisions and `acceptance.feature`.
- addressed: `kogen-build`, `kogen-coordinator`, and `kogen-review` integration exercises real `build.Build`, `route.Cycle`, and `review.Independent`; source request; contract `features/steps/stop-committing-intent-dir__driver/main.go`.
- addressed: existing build, coordinator, and review tests pass (with assertions expecting `.kogen/intents/<slug>/` in `HEAD` updated); source request; contract Tests.

## Tests
- Commit excludes `.kogen/intents/<slug>/` and keeps files on disk: scenario "Build commits product changes without the intent directory" (scenario)
- Changes only under `.kogen/intents/<slug>/` create no empty commit: scenario "Build with only intent directory changes creates no commit" (scenario)
- Other and own intents stay out of the committed tree while remaining on disk: `TestOtherIntentsStayOutOfTheCandidateAndTheCommit` in `build/commit_test.go` (integration)
- Already-landed resume provenance accepts stripped commit tree: scenario "Build commits product changes without the intent directory" (integration)
- Existing coordinator and review integration contracts: `consumes/kogen-coordinator` and `consumes/kogen-review` tests (existing)

## Feasibility
- none
