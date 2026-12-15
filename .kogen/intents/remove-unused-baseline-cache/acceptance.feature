Feature: Remove the unused baseline cache without retiring live receipts
  Scenario: Retire only the unused cache
    Then remove-unused-baseline-cache: no current cache artifacts remain
