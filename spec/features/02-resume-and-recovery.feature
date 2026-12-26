Feature: Resume, continuation, correction, recovery, and pure removal

  @RES-1
  Scenario: Resume preflight refuses malformed IDs, missing runs, corrupt checkpoints, drifted candidates, changed approvals, and altered indexes
    Given a stopped native Build checkpoint in a kogen-build repository
    When build.Resume runs with an invalid ID, an unknown ID, a corrupt checkpoint, a drifted candidate file, a modified approval file, and a staged index change
    Then every invalid resume refuses with its expected reason before creating any new run directory

  @RES-2
  Scenario: Resume commits a commit_failed checkpoint directly and reports an already-landed Build without adding a commit
    Given a kogen-build repository with a definite StageCommitFailed checkpoint and another repository with a StageLanded Build
    When build.Resume runs on each checkout
    Then the commit_failed resume commits the reviewed tree directly without builder, check, or review runs
    And the landed resume exits 0 without creating a new commit or run

  @RES-3
  Scenario: Commit-failed resume replays cleanly onto a non-conflicting moved HEAD and refuses protected or conflicting upstream moves
    Given a kogen-build repository with a StageCommitFailed checkpoint whose branch HEAD advances cleanly on an unrelated file
    When build.Resume runs on the moved branch
    Then Resume replays the delta onto the moved HEAD, runs fresh verification and fresh review, and commits on top of the moved HEAD
    When instead the moved HEAD is detached, modifies a protected file, or conflicts with the candidate
    Then Resume refuses without moving HEAD

  @RES-4
  Scenario: PrepareContinuation observes read-only and ExecuteContinuation requires matching evidence and trusted admission
    Given a stopped native Build checkpoint in a kogen-build repository
    When PrepareContinuation runs on an eligible checkpoint and on a drifted checkpoint
    Then PrepareContinuation writes no Git objects or runs, echoes binding, lists required roles and checks, and reports held_reason on drift
    When ExecuteContinuation runs with nil admission, mismatched binding, failing admission, and valid admission
    Then invalid executions refuse without creating a run and valid admission commits the resumed Build

  @RES-5
  Scenario: PrepareCorrection and ExecuteCorrection validate no_progress custody, refuse red fixes, land valid fixes, and block replay
    Given a kogen-build repository with a Build stopped as no_progress and another stopped with a different outcome
    When PrepareCorrection runs on the non-no_progress Build and on a checkout editing a protected or .kogen path
    Then both preparations are refused without creating runs
    When the no_progress candidate is fixed to fail checks versus fixed to pass checks, and ExecuteCorrection is replayed after landing
    Then the failing fix stops as verification/correction_red without review or commit, the passing fix lands without builder rounds, and replay after landing is refused

  @RES-6
  Scenario: Recover refuses invalid targets and archives and cleans a valid builder-reported protected blocker
    Given a kogen-build repository with a completed BUILDER-REPORTED build_blocked run and implementation edits
    When build.Recover runs with a relative output, an inside-checkout output, an existing output, a non-blocked run, and a drifted candidate
    Then every invalid recovery is refused without altering the checkout
    When build.Recover runs with a new external output directory
    Then the archive holds before, candidate, manifest.json, correction.md, context.md, and run custody, the recovery receipt records cleaned, and only implementation edits are reverted

  @RES-7
  Scenario: Pure-removal Intent without acceptance.feature verifies through declared one-time proofs
    Given a kogen-build repository with an approved pure-removal Intent declaring a one-time proof
    When the proof command fails on the candidate, then passes after the builder removes the target file
    Then the failing proof keeps verification red and the passing proof lands the removal commit
