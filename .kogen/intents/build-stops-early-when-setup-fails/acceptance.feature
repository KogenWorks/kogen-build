Feature: Stop a Build early when its setup fails
  # "When the builder did edit something, or when a check and not the setup failed, everything stays as it is."

  Scenario: Setup that fails again after an answer without an edit ends the Build
    Then build-stops-early-when-setup-fails: the Build in the "persistent" fixture ends as specified

  Scenario: The ending names the failed setup with command, exit code and first output lines
    Then build-stops-early-when-setup-fails: the Build in the "external" fixture ends as specified

  Scenario: Setup that passes when repeated lets the Build go on to its checks
    Then build-stops-early-when-setup-fails: the Build in the "transient" fixture ends as specified

  Scenario: A setup failure caused by the builder's edit and corrected lets the Build go on
    Then build-stops-early-when-setup-fails: the Build in the "corrected" fixture ends as specified

  Scenario: A failing check without edits keeps its notices and its ending
    Then build-stops-early-when-setup-fails: the Build in the "check" fixture ends as specified
