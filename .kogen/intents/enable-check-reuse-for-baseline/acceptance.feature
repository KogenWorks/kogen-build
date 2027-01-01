# model: none — reuse is a deterministic key lookup made by one Build at a time
Feature: Reuse passing baseline checks on an unchanged tree

  Scenario: Acceptance 1, a repeat run with unchanged tree and check identity
    Given enable-check-reuse-for-baseline: a disposable Git repository with one configured check
    When enable-check-reuse-for-baseline: I run the Builds of case "repeat"
    Then enable-check-reuse-for-baseline: the repeat Build does not run the check and reuse_shadow reports would_reuse true and agrees true

  Scenario: Acceptance 1, the next Intent's Build reuses the passing receipt of the landed tree
    Given enable-check-reuse-for-baseline: a disposable Git repository with one configured check
    When enable-check-reuse-for-baseline: I run the Builds of case "landed"
    Then enable-check-reuse-for-baseline: the next Build on the landed tree does not run the check and reuse_shadow reports would_reuse true and agrees true

  Scenario: Acceptance 2, baseline wall time drops without skipping changed inputs
    Given enable-check-reuse-for-baseline: a disposable Git repository with one configured check
    When enable-check-reuse-for-baseline: I run the Builds of case "wall"
    Then enable-check-reuse-for-baseline: the unchanged tree has a shorter baseline and a changed tracked file runs the check again with would_reuse false
