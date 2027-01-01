# model: none — the order of two gates in one sequential Build; no concurrency and no new state
# The first entry of every order is the baseline run of the full command, made before any edit.
Feature: Targeted-first verify in kogen-build

# Acceptance 1
  Scenario: A red targeted check of a builder edit stops before the full suite
    Given adopt-kogen-build-targeted-first-verify: a project whose check has a targeted command and a full command
    When adopt-kogen-build-targeted-first-verify: Kogen builds it in the case "builder-targeted-red"
    Then adopt-kogen-build-targeted-first-verify: the checks ran in the order "full, targeted, targeted, full"
    And adopt-kogen-build-targeted-first-verify: the Build made 1 commit

  Scenario: A red targeted check of a reviewer repair stops before the full suite
    Given adopt-kogen-build-targeted-first-verify: a project whose check has a targeted command and a full command
    When adopt-kogen-build-targeted-first-verify: Kogen builds it in the case "reviewer-targeted-red"
    Then adopt-kogen-build-targeted-first-verify: the checks ran in the order "full, targeted, full, targeted, targeted, full"
    And adopt-kogen-build-targeted-first-verify: the Build made 1 commit

# Acceptance 2
  Scenario: Green targeted checks are followed by the full suite
    Given adopt-kogen-build-targeted-first-verify: a project whose check has a targeted command and a full command
    When adopt-kogen-build-targeted-first-verify: Kogen builds it in the case "full-green"
    Then adopt-kogen-build-targeted-first-verify: the checks ran in the order "full, targeted, full"
    And adopt-kogen-build-targeted-first-verify: the Build made 1 commit

  Scenario: A red full suite after green targeted checks is not committed
    Given adopt-kogen-build-targeted-first-verify: a project whose check has a targeted command and a full command
    When adopt-kogen-build-targeted-first-verify: Kogen builds it in the case "full-red"
    Then adopt-kogen-build-targeted-first-verify: the checks ran in the order "full, targeted, full"
    And adopt-kogen-build-targeted-first-verify: the Build made 0 commits
