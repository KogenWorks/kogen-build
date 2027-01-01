Feature: The build tests fit Go's default timeout

  Scenario: The review allowance tests pass and cost less CPU
    Given repair-main-6c49953d: the test binary holding "TestKReviewRetrySeparateAllowances" is compiled
    When repair-main-6c49953d: the binary runs that test
    Then repair-main-6c49953d: the case starting "S-DECREL" passes
    And repair-main-6c49953d: the case starting "reverse_order_in_a_fresh_review" passes
    And repair-main-6c49953d: the run costs at most 6.0 CPU seconds
