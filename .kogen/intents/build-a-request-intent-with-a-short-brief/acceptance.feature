Feature: Build request Intents with a short brief
  This feature verifies that a request Intent with an empty Acceptance list builds without acceptance.feature using a lean brief and Scenarioless verification, carries the whole brief into native stall recovery, leaves non-request Intents unchanged, and pins the landed prerequisite modules in go.mod.

  Scenario: Request Intent builds without acceptance.feature and gets a lean brief
    Given build-a-request-intent-with-a-short-brief: a driver environment is prepared
    When build-a-request-intent-with-a-short-brief: the Build runs for a request Intent without acceptance.feature that quotes a design reference, a failing one-time proof, and triple-backtick code
    Then build-a-request-intent-with-a-short-brief: the Build succeeds and commits the candidate
    And build-a-request-intent-with-a-short-brief: package facts record package_state as valid
    And build-a-request-intent-with-a-short-brief: the builder opening request has one non-empty text block without README, testing rules, source provenance, acceptance feature, file list, or screen script lines
    And build-a-request-intent-with-a-short-brief: the builder opening request widens the Intent fence so configured commands, protected paths, and working rules stay outside any code fence
    And build-a-request-intent-with-a-short-brief: the builder opening request includes configured commands, protected paths, working rules, and the required notices
    And build-a-request-intent-with-a-short-brief: the native builder system prompt is unchanged

  Scenario: Native stall recovery carries the whole brief for a request Intent
    Given build-a-request-intent-with-a-short-brief: a driver environment is prepared
    When build-a-request-intent-with-a-short-brief: the Build runs for a request Intent whose builder stalls before repairing
    Then build-a-request-intent-with-a-short-brief: the recovery conversation receives the Intent, configured commands, protected paths, and working rules

  Scenario: Standard Intent with a Request heading keeps the whole brief
    Given build-a-request-intent-with-a-short-brief: a driver environment is prepared
    When build-a-request-intent-with-a-short-brief: the Build runs for both a marked request Intent and a standard Intent with a Request heading
    Then build-a-request-intent-with-a-short-brief: the marked request Intent builds with the lean single-block brief
    And build-a-request-intent-with-a-short-brief: the standard Intent builds with the full two-block brief including README, testing rules, source provenance, acceptance feature, and file list

  Scenario: Module pins match the landed prerequisites
    Given build-a-request-intent-with-a-short-brief: the repository go.mod file is readable
    When build-a-request-intent-with-a-short-brief: go.mod is inspected for prerequisite module pins
    Then build-a-request-intent-with-a-short-brief: go.mod pins kogen-verification at f40ef2070e1e, kogen-executor at c8650ee652c8, and kogen-review at 7fc199ba3f0f
