Feature: Review of a pure removal reads the checkout

  This feature runs real Builds of a package without an acceptance feature, with the independent review and a scripted model provider.

  Background:
    Given pure-removal-review-reads-the-checkout: the review probe is available

  Scenario: The review of a pure removal repairs an existing file in the checkout
    When pure-removal-review-reads-the-checkout: Build runs a pure removal whose reviewer repairs a file
    Then pure-removal-review-reads-the-checkout: the reviewer was given the checkout as its candidate root for "review"
    And pure-removal-review-reads-the-checkout: review material was made from each of those inputs
    And pure-removal-review-reads-the-checkout: no acceptance.feature was in the checkout during or after the review
    And pure-removal-review-reads-the-checkout: the Build lands one commit that removes "gone.txt" and holds "repaired" in "app.txt"

  Scenario: The resumed review of a pure removal reads the checkout
    When pure-removal-review-reads-the-checkout: a pure removal stops on a blocking review finding and is resumed with a repair
    Then pure-removal-review-reads-the-checkout: the first Build stopped as "review_blocked" with the finding "app.txt:1: Original unresolved requirement"
    And pure-removal-review-reads-the-checkout: the reviewer was given the checkout as its candidate root for "review, resume"
    And pure-removal-review-reads-the-checkout: review material was made from each of those inputs
    And pure-removal-review-reads-the-checkout: no acceptance.feature was in the checkout during or after the review
    And pure-removal-review-reads-the-checkout: the Build lands one commit that removes "gone.txt" and holds "repaired" in "app.txt"
