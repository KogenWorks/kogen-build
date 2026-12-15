Feature: Report evidence rather than assigning fault for timeouts
  Offline reproduction of remove-opencode-go-provider on linux-macbook, Build 4e9de41c.
  The 15 Dec 17:49 UTC EU isolation passed on 86033c38 and failed with only the
  three-file patch (session_cache_identity_test.go:99: loop/invalid_task).
  This is context, not evidence of why provider timed out.

  Scenario: Mixed output
    When report-mixed-timeout-and-test-failures: go-test repeats mixed output
    Then report-mixed-timeout-and-test-failures: the neutral stop reports these facts
      | passes | 5 and 6 |
      | timeout | panic: test timed out after 10m0s |
      | failed | TestSessionCacheIdentityIsTheSessionID/opencode-go |
      | resume | kogen intent resume 4e9de41c |
      | code | environment/host_or_base_failure |
      | exit | 3 |

  Scenario: Timeout alone
    When report-mixed-timeout-and-test-failures: go-test repeats only output
    Then report-mixed-timeout-and-test-failures: the neutral stop reports these facts
      | passes | 5 and 6 |
      | timeout | panic: test timed out after 10m0s |
      | failed | |
      | resume | kogen intent resume 4e9de41c |
      | code | environment/host_or_base_failure |
      | exit | 3 |
