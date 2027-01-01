Feature: Spec check with temporary files under a home folder

  This feature repairs the spec check that fails on main of KogenWorks/kogen-build at commit f86c1b9fb1a035bc94464f3b0006f8e5eaf59b39.

  Scenario: The spec check passes with temporary files under a home folder
    Given repair-main-f86c1b9f: an empty temporary folder inside the home folder of the made-up user "alice"
    When repair-main-f86c1b9f: "sh spec/check.sh" runs with TMPDIR and GOTMPDIR set to that folder
    Then repair-main-f86c1b9f: the command exits with status 0
    And repair-main-f86c1b9f: the output has the line "PASS"
