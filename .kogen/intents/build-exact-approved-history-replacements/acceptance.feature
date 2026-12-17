Feature: Authenticate each historical replacement
  The TestExactHistoryProbe case uses .kogen/intents/other/acceptance.feature,
  replacing Feature: other with Feature: edited (each ends in LF).
  The mixed feature keeps Scenario: retained and removes Scenario: obsolete.

  Scenario: Exact replacement with retained history and independent guards
    Then build-exact-approved-history-replacements: only exact authorized history lands
      | case       | expected outcome                                      |
      | exact      | reviewed commit of approved bytes, other steps retained |
      | mixed      | reviewed commit retaining the approved scenario       |
      | retire     | reviewed commit also deleting retired steps           |
      | edit       | history_changed for unlisted steps edit only          |
      | delete     | history_changed for unlisted steps deletion only      |
      | before     | refuse wrong original bytes                           |
      | after      | refuse changed replacement                            |
      | remove     | refuse deletion instead of replacement                |
      | base       | refuse stale base                                     |
      | approval   | refuse stale baseline approval                        |
      | marker     | refuse different approved proposal digest             |
      | missing    | refuse absent proposal                                |
      | substitute | refuse substituted proposal bytes                     |
      | alias      | refuse aliased proposal path                          |
      | guard      | refuse unrelated protected configuration change       |
