Feature: Build lifecycle and custody

  @BLD-1
  Scenario: Pre-run refusals reject unapproved, modified, dirty, missing-acceptance, and missing-identity checkouts without creating runs
    Given a fresh kogen-build repository with an approved Intent
    When build.Build is invoked for an unapproved Intent, a post-approval edited Intent, a dirty working tree, a missing acceptance feature without one-time proofs, and a checkout without Git commit identity
    Then every pre-run refusal returns its expected exit code and structured error class/reason without creating any run directory or moving HEAD

  @BLD-2
  Scenario: Native Build lands a verified and approved candidate and handles an already-present candidate without adding a commit
    Given a fresh kogen-build repository with an approved Intent
    When the native builder edits "app.txt" and finishes, checks pass, and independent review approves
    Then Build exits 0, advances HEAD by one commit containing the edit, and removes the approval file
    When a second approved Intent makes no tree change from HEAD
    Then Build exits 0 without advancing HEAD

  @BLD-3
  Scenario: Every Build gets the short brief, with the acceptance feature only for an Intent that has one
    Given a fresh kogen-build repository with a request Intent without acceptance.feature and an ordinary Intent repository
    When both Builds run their opening builder request
    Then the request Intent Build lands with builder-written acceptance.feature, neither opening brief includes README, testing rules, or a file index, and only the ordinary Intent brief includes its acceptance feature

  @BLD-4
  Scenario: Baseline protection auto-restores once then stops, and historical files refuse edits while allowing declared retirement deletion
    Given a fresh kogen-build repository with an earlier Intent owning "features/steps/old__steps.js"
    When a shell call edits an approved baseline file once, then edits it a second time
    Then the first edit is auto-restored and warned, and the second stops the Build as candidate/baseline_changed without committing
    When a Build edits the earlier Intent's tracked file versus deletes it under an explicit retirement sentence
    Then editing stops commit as candidate/history_changed, editing a retired file also stops as candidate/history_changed, and deleting the retired file lands
    When a Build deletes the earlier Intent's folder versus its step file under the sentence that retires all earlier Intent folders
    Then deleting the folder lands and deleting the step file stops as candidate/history_changed

  @BLD-5
  Scenario: Allowed protected edits land after verification with the edited config and refuse aliased files
    Given a fresh kogen-build repository whose Intent allows adding a check to .kogen/project.yaml
    When Build runs with an edited .kogen/project.yaml versus a candidate that replaces it with a symlink
    Then the edited Build runs the newly added check and lands the edited bytes, while the symlink stops as candidate/baseline_changed without committing

  @BLD-6
  Scenario: Verification enforces added-silencing, out-of-scope pre-failing checks, and check-applicability policy
    Given a fresh kogen-build repository with configured checks
    When a candidate adds an unpermitted nolint comment versus one permitted by a standalone Intent sentence
    Then the unpermitted comment fails the added-silencing check while the permitted comment passes
    When a repository has an out-of-scope check already failing on the untouched tree
    Then Build records failed_before_any_edit and stops as environment/repo_pre_failing once in-scope checks pass
    When a repository opts into .kogen/check-applicability.json in protect
    Then mapped edits skip non-matching checks while an unmapped edit runs all configured checks

  @BLD-7
  Scenario: No-progress stops after unchanged text-only turns, blockers must be grounded, and invalid reviews retry up to three times
    Given a fresh kogen-build repository with an approved Intent
    When the builder leaves a failing tree unchanged across repeated text-only rounds
    Then Build stops as candidate/no_progress after one fresh recovery conversation without re-running verification on unchanged rounds
    When the builder reports an unbacked blocker versus a blocker backed by a red pass
    Then the unbacked blocker returns feedback without stopping while the backed blocker stops as candidate/build_blocked
    When independent review repeatedly ends as review_invalid on a green tree
    Then Build automatically runs 3 fresh reviews before stopping with a review_only checkpoint

  @BLD-8
  Scenario: Screen Builds enforce screen script lines, protected features, and start-base acceptance, and external builders compare design captures
    Given a fresh kogen-build repository with a kogen-design-reference Intent and executable scripts/screen whose acceptance already passes on start HEAD
    When the native screen Build runs its first green pass
    Then the opening brief replaces the acceptance line with scripts/screen, protects features/ and scripts/screen, and stops as candidate/acceptance_passes_on_base
    When an external image-capable builder finishes green with a kept capture and makes two unchanged rounds without opening both files
    Then Build stops as candidate/design_comparison_missing

  @BLD-9
  Scenario: A proven patch lands with no builder request and only as the exact named tree
    Given a fresh kogen-build repository with a request Intent naming a proven patch file in the checkout
    When Build runs for the named tree and for a different tree
    Then the named tree lands as one commit without the patch file and removes it with no builder request while the other stops as candidate/proven_tree without a run

  @BLD-10
  Scenario: A Build lands its lasting scenarios, says why it needs none, and refuses unused step files
    Given fresh kogen-build repositories for an observable change, an unobservable change and an unused step file
    When each Build runs
    Then the observable change lands with a spec feature only after Build asks for it, the unobservable change lands with its reason, and the unused step file is named and not committed
