Feature: Private information guard

  This feature lets synthetic placeholders through in test files and reports real findings before review.

  Scenario: Synthetic placeholders in test, step and fixture files land
    Given fix-private-info-guard-false-positive-and-timing: a Build of a fixture project
    When fix-private-info-guard-false-positive-and-timing: the builder adds these credential assignments
      | path                   | name          | value                |
      | features/steps/seat.js | secret        | synthetic-pass-123   |
      | build/testdata/db.txt  | password      | my-PLACEHOLDER-value |
      | spec/fixtures/db.txt   | passwd        | Dummy-value-123      |
      | pkg/db_test.go         | api_key       | Example-key-123      |
      | web/db.test.js         | access_token  | FAKE-token-123       |
      | web/db.spec.ts         | auth_token    | fake-token-456       |
      | testdata/client.txt    | client_secret | synthetic-client-123 |
    Then fix-private-info-guard-false-positive-and-timing: the Build lands after one review without asking for a repair

  Scenario: Synthetic placeholders outside test files and real values in test files are repaired before review
    Given fix-private-info-guard-false-positive-and-timing: a Build of a fixture project
    When fix-private-info-guard-false-positive-and-timing: the builder adds these credential assignments
      | path                   | name             | value                              |
      | app/config.go          | password         | synthetic-pass-123                 |
      | app/latest.go          | secret           | placeholder-value                  |
      | myfixtures/db.txt      | api_key          | dummy-key-123                      |
      | features/steps/real.js | secret           | hunter2hunter2                     |
      | pkg/mixed_test.go      | password, secret | synthetic-pass-123, hunter2hunter2 |
    Then fix-private-info-guard-false-positive-and-timing: every added line is reported to the builder as a secret before any review
    And fix-private-info-guard-false-positive-and-timing: the repaired Build lands after one review

  Scenario: Real token prefixes in test files are still reported
    Given fix-private-info-guard-false-positive-and-timing: a Build of a fixture project
    When fix-private-info-guard-false-positive-and-timing: the builder adds these tokens
      | path                 | prefix   |
      | features/steps/gh.js | ghp_     |
      | testdata/stripe.txt  | sk_live_ |
    Then fix-private-info-guard-false-positive-and-timing: every added line is reported to the builder as a secret before any review
    And fix-private-info-guard-false-positive-and-timing: the repaired Build lands after one review
