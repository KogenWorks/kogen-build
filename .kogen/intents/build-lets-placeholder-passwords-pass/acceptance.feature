# model: none — a stateless rule on the path and value of one added line
Feature: Placeholder passwords pass the private check

  Scenario: Acceptance 1 - a name in angle brackets in a Markdown file commits
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "<database-password>" and user "admin" to "INSTALL.md"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build commits

  Scenario: Acceptance 2 - the words user and password in a source file commit
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "password" and user "user" to "app/help.go.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build commits

  Scenario: Need - placeholders pass in every file, in addresses and assignments
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "$DB_PASSWORD" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "${DB_PASSWORD}" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "<database-password>" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "password" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "$DB_PASSWORD" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "$DB_PASSWORD" to "api_key" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "$DB_PASSWORD" to "auth_token" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "${DB_PASSWORD}" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "${DB_PASSWORD}" to "api_key" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "${DB_PASSWORD}" to "auth_token" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "<database-password>" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "<database-password>" to "api_key" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "<database-password>" to "auth_token" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "password" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "password" to "api_key" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "password" to "auth_token" in "app/config.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build commits

  Scenario: Acceptance 3 - a fixture value commits in a step file
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "fixture" to "api_key" in "features/steps/extra.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build commits

  Scenario: Need - made-up values pass as the password in an address in test files
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "fixture" and user "admin" to "tests/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "dummy-pass" and user "admin" to "tests/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "my-fixture-value" and user "admin" to "tests/urls.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build commits

  Scenario: Acceptance 3 and 4 - fixture and made-up values are refused in a source file
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "fixture" to "api_key" in "app/config.js"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "fixture" and user "admin" to "app/config.js"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "dummy-pass" and user "admin" to "app/config.js"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build refuses every added line by file, line and kind without its value

  Scenario: Acceptance 4 and 6 - a realistic password is refused in every file
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "Tr7vQz9mLp2x" and user "admin" to "README.md"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "Tr7vQz9mLp2x" and user "admin" to "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "Tr7vQz9mLp2x" and user "admin" to "tests/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "Tr7vQz9mLp2x" and user "admin" to "features/steps/extra.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "Tr7vQz9mLp2x" to "password" in "README.md"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "Tr7vQz9mLp2x" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "Tr7vQz9mLp2x" to "password" in "tests/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "Tr7vQz9mLp2x" to "password" in "features/steps/extra.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build refuses every added line by file, line and kind without its value

  Scenario: Need - values that only resemble a placeholder are refused
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "Password" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "password123" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "${DB_PASSWORD:-Tr7vQz9mLp2x}" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds an address with password "<Tr7vQz9mLp2x>Tr7vQz9mLp2x" and user "admin" to "app/urls.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "Password" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "password123" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "<database-password>Tr7vQz9mLp2x" to "password" in "app/config.txt"
    And build-lets-placeholder-passwords-pass: the builder adds the assignment of "$DB_PASSWORD!Tr7vQz9mLp2x" to "password" in "app/config.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build refuses every added line by file, line and kind without its value

  Scenario: Acceptance 4 and 6 - one real value beside a placeholder is refused
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds lines holding a placeholder and a real value to "README.md"
    And build-lets-placeholder-passwords-pass: the builder adds lines holding a placeholder and a real value to "tests/urls.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build refuses every added line by file, line and kind without its value

  Scenario: Acceptance 5 and 6 - known key formats are refused everywhere
    Given build-lets-placeholder-passwords-pass: a Build of a fixture project
    And build-lets-placeholder-passwords-pass: the builder adds every known key format with placeholder words to "app/formats.txt"
    And build-lets-placeholder-passwords-pass: the builder adds every known key format with placeholder words to "features/steps/formats.txt"
    When build-lets-placeholder-passwords-pass: the Build runs
    Then build-lets-placeholder-passwords-pass: the Build refuses every added line by file, line and kind without its value
