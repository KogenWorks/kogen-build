Feature: Count the usage of failed agent rounds
  This feature runs real Builds over the package's stand-in executor, with no model and no
  network. Each table row is one agent round and the usage it returns; "-" is no usage.

  Scenario: A first round that fails without usage leaves the totals unknown
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                      | input | cached | output | cost |
      | fails with executor/failed | -     | -      | -      | -    |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=unknown cached=unknown output=unknown reasoning=unknown, estimate unknown)"
    And failed-round-usage-reaches-totals: executor.usage in result.json is exactly:
      """
      {"input": null, "cached": null, "output": null, "reasoning": null, "state": "unknown", "source": "harness"}
      """
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 0
    And failed-round-usage-reaches-totals: the Build stops with "executor/failed"

  Scenario: A first round that fails with usage has it counted
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                      | input | cached | output | cost |
      | fails with executor/failed | 100   | 10     | 40     | 0.25 |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=100 cached=10 output=40 reasoning=unknown, estimate $0.2500)"
    And failed-round-usage-reaches-totals: executor.usage in result.json is exactly:
      """
      {"input": 100, "cached": 10, "output": 40, "reasoning": null, "state": "partial", "source": "harness", "cost_usd": 0.25}
      """
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 0
    And failed-round-usage-reaches-totals: the Build stops with "executor/failed"

  Scenario: A later round that fails with usage adds it to the finished rounds
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                      | input | cached | output | cost |
      | finishes on a red tree     | 100   | 10     | 40     | 0.25 |
      | fails with executor/failed | 50    | 5      | 20     | 0.25 |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=150 cached=15 output=60 reasoning=unknown, estimate $0.5000)"
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 1
    And failed-round-usage-reaches-totals: the Build stops with "executor/failed"

  Scenario: A finished round stopped by the protected-file check has its usage counted
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                                             | input | cached | output | cost |
      | changes the approved acceptance file and finishes | 100   | 10     | 40     | 0.25 |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=100 cached=10 output=40 reasoning=unknown, estimate $0.2500)"
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 0
    And failed-round-usage-reaches-totals: the Build stops with "candidate/baseline_changed"

  Scenario: A failed round stopped by the HEAD check has its usage counted
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                                     | input | cached | output | cost |
      | moves HEAD and fails with executor/failed | 100   | 10     | 40     | 0.25 |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=100 cached=10 output=40 reasoning=unknown, estimate $0.2500)"
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 0
    And failed-round-usage-reaches-totals: the Build stops with "candidate/head_moved"

  Scenario: A later round that fails without usage leaves the totals as they were
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                      | input | cached | output | cost |
      | finishes on a red tree     | 100   | 10     | 40     | 0.25 |
      | fails with executor/failed | -     | -      | -      | -    |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=100 cached=10 output=40 reasoning=unknown, estimate $0.2500)"
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 1
    And failed-round-usage-reaches-totals: the Build stops with "executor/failed"

  Scenario: Totals carry through usage-limit stops and resumes
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                           | input | cached | output | cost |
      | fails with executor/usage_limit | -     | -      | -      | -    |
      | fails with executor/usage_limit | 100   | 10     | 40     | 0.25 |
      | finishes on a green tree        | 50    | 5      | 20     | 0.25 |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=150 cached=15 output=60 reasoning=unknown, estimate $0.5000)"
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 1
    And failed-round-usage-reaches-totals: the Build lands

  Scenario: A finished round that reports no usage still makes the totals unknown
    Given failed-round-usage-reaches-totals: a Build whose agent rounds are:
      | round                    | input | cached | output | cost |
      | finishes on a red tree   | -     | -      | -      | -    |
      | finishes on a green tree | 100   | 10     | 40     | 0.25 |
    When failed-round-usage-reaches-totals: the Build has run, resumed after each usage limit
    Then failed-round-usage-reaches-totals: the output has the line "  executor: claude-code (harness-reported tokens input=unknown cached=unknown output=unknown reasoning=unknown, estimate unknown)"
    And failed-round-usage-reaches-totals: executor.rounds in result.json is 2
    And failed-round-usage-reaches-totals: the Build lands
