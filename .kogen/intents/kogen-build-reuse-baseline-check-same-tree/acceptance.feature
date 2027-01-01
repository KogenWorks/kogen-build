Feature: Reuse a passed baseline check on the same tree

  This feature covers Builds whose Intent allows a protected edit, which run
  every configured check again even on the tree the check already passed on.

  Scenario: A check that passed on a tree is not run on it again
    Given kogen-build-reuse-baseline-check-same-tree: Builds with one configured check whose Intent allows editing a protected lockfile
    When kogen-build-reuse-baseline-check-same-tree: they run with the builder leaving, refreshing and emptying the lockfile
    Then kogen-build-reuse-baseline-check-same-tree: the unchanged Build landed after running the check 1 time
    And kogen-build-reuse-baseline-check-same-tree: the refreshed Build landed after running the check 2 times
    And kogen-build-reuse-baseline-check-same-tree: the emptied Build did not land and its builder was told the lockfile must not be empty
