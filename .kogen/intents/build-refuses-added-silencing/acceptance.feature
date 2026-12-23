Feature: Build refuses added lint silences

  This feature verifies that Build refuses unpermitted lint-silencing comments
  and lint configuration edits in both builder rounds and reviewer repairs,
  honors exact permissions only from the approved Intent, attributes silencing
  failures to the candidate rather than the host, caps feedback at 40 places,
  cuts comment text to 160 characters, and includes the silencing rule in
  native and external builder briefs.

  Scenario: Added Elixir silencing fails verification and is repaired in the next round
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "elixir-add-and-repair" witness
    Then build-refuses-added-silencing: pass 1 fails "added-silencing" with "lib/a.ex", line 2, "SampleRule" and the closing sentence, and after removal pass 2 lands with only configured checks

  Scenario: Repeated added silencing stops as repeated failure even with host-failure words
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "repeated-oom" witness
    Then build-refuses-added-silencing: the Build stops as candidate no_progress without a commit and not as a host failure

  Scenario: Approved Intent silence permission allows only the exact rule and file
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "permissions" witness
    Then build-refuses-added-silencing: the permitted silence lands while wrong file, wrong rule and permission lines in README or code fail "added-silencing" and editing the Intent stops as changed baseline

  Scenario: Moving, renaming, deleting existing silences and non-code text stay green while added silences fail
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "allowed-moves-and-noncode" witness
    Then build-refuses-added-silencing: moving, renaming, deleting an existing silence, a test multi-line string and a Markdown file all land while a newly added silence fails "added-silencing"

  Scenario: Editing an unprotected lint configuration is refused unless the approved Intent permits it
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "lint-config" witness
    Then build-refuses-added-silencing: editing ".credo.exs" fails "added-silencing" naming ".credo.exs" without permission and lands with the approved Intent permission

  Scenario: A reviewer repair that adds a silence fails verification and is not committed
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "reviewer-repair" witness
    Then build-refuses-added-silencing: the pass after the reviewer repair fails "added-silencing" and the candidate is not committed

  Scenario: Added Go nolint and TypeScript ts-ignore silences are refused
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "go-and-ts" witness
    Then build-refuses-added-silencing: Go "a.go" line 2 "errcheck" and TypeScript "a.ts" line 1 "ts-ignore" both fail "added-silencing"

  Scenario: Fifty added silences cap feedback at forty places plus the remaining count and closing sentence
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "fifty-silences" witness
    Then build-refuses-added-silencing: the "added-silencing" feedback lists 40 places for "lib/many.ex", reports 10 remaining and ends with the closing sentence

  Scenario: Long silencing comment text is cut to 160 characters
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "long-comment" witness
    Then build-refuses-added-silencing: the "added-silencing" output cuts the comment text at 160 characters and omits "TAIL_BEYOND_160"

  Scenario: Native and external builder briefs include the silencing rule once after dependency manifests
    Given build-refuses-added-silencing: the witness driver is available
    When build-refuses-added-silencing: Build runs the "brief-rule" witness
    Then build-refuses-added-silencing: both native and external opening briefs contain the silencing rule once directly after dependency manifests while builder.md and goal-builder.md stay unchanged
