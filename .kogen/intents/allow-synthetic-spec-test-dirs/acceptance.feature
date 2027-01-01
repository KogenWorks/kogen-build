# model: none — a stateless rule on the path and value of one added line
Feature: Synthetic fixtures are allowed in spec and test dirs

  Scenario: Acceptance 1 - synthetic values land in every fixture directory
    Given allow-synthetic-spec-test-dirs: a Build of a fixture project
    When allow-synthetic-spec-test-dirs: the builder adds these credential assignments
      | path                   | name     | value              |
      | spec/steps/login.rb    | password | synthetic-pass-123 |
      | spec/features/login.rb | password | synthetic-pass-123 |
      | test/login.rb          | password | synthetic-pass-123 |
      | tests/login.py         | password | synthetic-pass-123 |
      | app/test/helpers/a.rb  | password | synthetic-pass-123 |
      | features/steps/a.js    | password | synthetic-pass-123 |
      | pkg/testdata/a.txt     | password | synthetic-pass-123 |
      | fixtures/a.txt         | password | synthetic-pass-123 |
    Then allow-synthetic-spec-test-dirs: the Build lands after one review without asking for a repair

  Scenario: Acceptance 1 - other directories and real values are still refused
    Given allow-synthetic-spec-test-dirs: a Build of a fixture project
    When allow-synthetic-spec-test-dirs: the builder adds these credential assignments
      | path           | name     | value              |
      | app/config.rb  | password | synthetic-pass-123 |
      | latest/a.rb    | password | synthetic-pass-123 |
      | mytests/a.rb   | password | synthetic-pass-123 |
      | spec/other.rb  | password | synthetic-pass-123 |
      | test/real.rb   | password | hunter2hunter2     |
    Then allow-synthetic-spec-test-dirs: every added line is reported to the builder as a secret before any review

  Scenario: Acceptance 2 - synthetic markers match in any letter case
    Given allow-synthetic-spec-test-dirs: a Build of a fixture project
    When allow-synthetic-spec-test-dirs: the builder adds these credential assignments
      | path           | name     | value                        |
      | test/a.rb      | password | Synthetic-long-password-81!  |
      | fixtures/b.txt | password | PLACEHOLDER-long-password-81 |
    Then allow-synthetic-spec-test-dirs: the Build lands after one review without asking for a repair

# Acceptance 3 has no scenario: it asks for unit tests in build/ and a passing `go test ./build/...`; the configured go-test check runs them.
