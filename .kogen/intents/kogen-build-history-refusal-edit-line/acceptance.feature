# model: none — stateless refusal message formatting and edit-permission check with no ordering or concurrency
# Retirement stays named; what is refused does not change.

Feature: Name the edit line when history is refused

  Scenario: After a Build changes two earlier Intent files, the message holds both lines, each with its path
    When kogen-build-history-refusal-edit-line: a Build changes two earlier Intent files
    Then kogen-build-history-refusal-edit-line: the refusal message holds both edit lines once each and still names retirement

  Scenario: The refusal of a single write holds the line for that file
    When kogen-build-history-refusal-edit-line: a single write targets an earlier Intent file
    Then kogen-build-history-refusal-edit-line: the refusal message holds the edit line for that file and still names retirement

  Scenario: A request carrying those lines lets the Build edit those files
    When kogen-build-history-refusal-edit-line: a Build carries edit lines for those two earlier Intent step files
    Then kogen-build-history-refusal-edit-line: the Build edits both files without refusal
