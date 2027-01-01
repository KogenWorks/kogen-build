# model: none — stateless prompt trimming and default late-context clearing threshold with no ordering or concurrency
Feature: Trim Build prompt and apply clearlate

  Scenario: kogen-build uses the trimmed Build system prompt by default
    When adopt-kogen-build-prompt-diet-20270101: I inspect the default Build system prompts and golden file
    Then adopt-kogen-build-prompt-diet-20270101: both Build prompts are trimmed below their previous sizes and keep required rules

  Scenario: clearlate is enabled in the default kogen-build execution path
    When adopt-kogen-build-prompt-diet-20270101: I run the clearlate context verification
    Then adopt-kogen-build-prompt-diet-20270101: stale earlier exchanges are reset during late repairs while keeping early requests untrimmed

  Scenario: Existing kogen-build tests pass and verify the trimmed prompt and clearlate behavior
    When adopt-kogen-build-prompt-diet-20270101: I run the build package prompt and context tests
    Then adopt-kogen-build-prompt-diet-20270101: the verification command succeeds with passing tests
