# model: none — the request has no state, order or concurrency of its own; it is about which Go test results are reused
# "no reduction in failure detection" is checked by the second scenario.
# The mean over the Factory's completed runs cannot be run here; the scenarios check the cache reuse that lowers it.
Feature: go-test verification reuses results for unchanged packages

  Scenario: A second verification pass on unchanged packages completes from the Go test cache
    Given a checkout of the project for cached go-test passes
    And the go-test check has passed in it
    When every file of that checkout is written again with the same content
    Then every tested package of the next go-test check is reported as cached

  Scenario: Reused results do not hide a failure
    Given a checkout of the project for cached go-test passes
    And the golden and CLI tests of build have passed in it
    When every file of that checkout is written again with the same content
    Then the golden and CLI tests of build are answered from the cache
    When a golden file of the checkout is changed
    Then the golden and CLI tests of build fail
    When the golden file is restored and the CLI source of the checkout is broken
    Then the golden and CLI tests of build fail
