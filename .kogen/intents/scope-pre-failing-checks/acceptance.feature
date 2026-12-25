Feature: Scope pre-failing check names to requirement sections

  This feature verifies that outOfScopePreFailing matches pre-failing check names only against requirement sections of IntentText while keeping failing-file matching on the whole IntentText.

  Background:
    Given scope-pre-failing-checks: the baseline scope probe is available

  Scenario: Pre-failing check named only in excluded sections stops at pass 1
    When scope-pre-failing-checks: a Build runs with a pre-failing check named only under Source comparison and Tests
    Then scope-pre-failing-checks: the Build stops at pass 1 with "environment/repo_pre_failing" and 0 repair rounds
    And scope-pre-failing-checks: the other configured checks "compile, spec" passed in pass 1
    And scope-pre-failing-checks: the candidate edit is kept with HEAD unchanged and a checkpoint saved

  Scenario: Scope is decided per section for check names and on the whole Intent for failing files
    When scope-pre-failing-checks: outOfScopePreFailing evaluates check names across sections and failing files under Tests
    Then scope-pre-failing-checks: check names in excluded sections are out of scope
    And scope-pre-failing-checks: check names in the preamble and other sections stay in scope
    And scope-pre-failing-checks: a failing file path named under Tests stays in scope
