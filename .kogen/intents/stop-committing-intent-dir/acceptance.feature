Feature: Stop committing the intent directory to product repositories

  This feature ensures kogen-build commits product changes without staging or
  committing the active intent directory while keeping those files on disk for
  verification and review.

  Scenario: Build commits product changes without the intent directory
    Given stop-committing-intent-dir: a product repository with an approved intent and a product change
    When stop-committing-intent-dir: the build runs with review enabled
    Then stop-committing-intent-dir: the committed tree excludes the intent directory and keeps its files on disk
    And stop-committing-intent-dir: resuming the landed build reports it is already landed

  Scenario: Build with only intent directory changes creates no commit
    Given stop-committing-intent-dir: a product repository whose only uncommitted files are in the intent directory
    When stop-committing-intent-dir: the build runs with review enabled
    Then stop-committing-intent-dir: HEAD is unchanged and the outcome is already_present
