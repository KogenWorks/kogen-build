Feature: Fail a Build that adds unrequested comments
  This feature verifies that a Build instructs the builder not to add code comments, rejects candidates that add unrequested comment lines, honors approved Intent permission lines, classifies blockers during a failing added-comments pass, and does not treat host-failure wording inside added comments as a host failure.

  Scenario: Opening message states the no-comments rule and 50 added comment lines fail with truncation
    Given added-comments-fail-the-build: a temporary repository with an existing commented file "base.go"
    When added-comments-fail-the-build: a Build runs where round 1 adds 50 comment lines in "a.go" and round 2 removes them
    Then added-comments-fail-the-build: the opening message states the no-comments rule
    And added-comments-fail-the-build: pass 1 fails "added-comments" with 40 lines for "a.go", "... and 10 more", no mention of "base.go", delete guidance, and blocker guidance for ".kogen/intents/fixture/intent.md"
    And added-comments-fail-the-build: the Build lands with a new commit

  Scenario: Approved Intent permission line lets comments in that file land
    Given added-comments-fail-the-build: a temporary repository whose approved Intent permits comments in "a.go" with reason "the Intent asks for a doc comment"
    When added-comments-fail-the-build: a Build runs where round 1 adds comments in "a.go" and "b.go" and round 2 removes the comment from "b.go"
    Then added-comments-fail-the-build: pass 1 fails "added-comments" naming "b.go" and not "a.go"
    And added-comments-fail-the-build: the Build lands with the comment in "a.go" committed

  Scenario: Blocker naming intent.md with a permission line for a flagged file stops as needs_rewrite
    Given added-comments-fail-the-build: a temporary repository
    When added-comments-fail-the-build: a Build runs where round 1 adds a comment in "a.go" and round 2 reports a blocker naming ".kogen/intents/fixture/intent.md" with reason "This change adds comments in a.go: the Intent asks for a doc comment."
    Then added-comments-fail-the-build: pass 1 fails "added-comments" naming "a.go"
    And added-comments-fail-the-build: the Build stops as "request/needs_rewrite" marked "BUILDER-REPORTED" naming "This change adds comments in a.go: the Intent asks for a doc comment." with edits in "a.go" left in place

  Scenario: Blocker with a permission line for an unflagged file stops as build_blocked
    Given added-comments-fail-the-build: a temporary repository
    When added-comments-fail-the-build: a Build runs where round 1 adds a comment in "a.go" and round 2 reports a blocker naming ".kogen/intents/fixture/intent.md" with reason "This change adds comments in other.go: not flagged."
    Then added-comments-fail-the-build: pass 1 fails "added-comments" naming "a.go"
    And added-comments-fail-the-build: the Build stops as "candidate/build_blocked" with edits in "a.go" left in place

  Scenario: Blocker without a permission line stops as build_blocked
    Given added-comments-fail-the-build: a temporary repository
    When added-comments-fail-the-build: a Build runs where round 1 adds a comment in "a.go" and round 2 reports a blocker naming ".kogen/intents/fixture/intent.md" with reason "the Intent asks for a doc comment in a.go"
    Then added-comments-fail-the-build: pass 1 fails "added-comments" naming "a.go"
    And added-comments-fail-the-build: the Build stops as "candidate/build_blocked" with edits in "a.go" left in place

  Scenario: Added comment with out of memory text does not trigger a host stop
    Given added-comments-fail-the-build: a temporary repository
    When added-comments-fail-the-build: a Build runs where rounds 1 and 2 add "out of memory" comments in "a.go" and round 3 removes them
    Then added-comments-fail-the-build: passes 1 and 2 both fail "added-comments" without stopping for the host
    And added-comments-fail-the-build: the Build lands with a new commit
