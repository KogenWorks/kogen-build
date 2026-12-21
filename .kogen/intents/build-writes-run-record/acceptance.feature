Feature: Build writes the run record

  This feature verifies that Build and Resume write Kogen's NDJSON run record
  under .kogen/local/records/<id>.ndjson with run_start, run_end, usage totals,
  tool_use, check_run, round sidecar feedback, stop classification, and resume
  lineage with parked wait.

  Scenario: A one-round landed Build writes run_start and run_end
    Given build-writes-run-record: the witness driver is available
    When build-writes-run-record: Build runs the "landed-one-round" witness
    Then build-writes-run-record: the run record exists with run_start for command "build" and slug "fixture" and run_end with outcome "landed" and rounds 1

  Scenario: Run record usage matches result.json usage
    Given build-writes-run-record: the witness driver is available
    When build-writes-run-record: Build runs the "landed-one-round" witness
    Then build-writes-run-record: run_end usage for build and review adds up to result.json usage in input, cached, output and reasoning

  Scenario: Tool calls record status and elapsed_ms and count failed reads
    Given build-writes-run-record: the witness driver is available
    When build-writes-run-record: Build runs the "tool-use-status" witness
    Then build-writes-run-record: tool_use records failed read_file and ok write_file with integer elapsed_ms and run_end counts 1 failed read_file

  Scenario: Checks record run and reused sources across Builds on the same tree
    Given build-writes-run-record: the witness driver is available
    When build-writes-run-record: Build runs the "check-run-and-reuse" witness
    Then build-writes-run-record: check_run records "lint" with exit 1 and source "run" in the first Build and source "reused" in the second Build

  Scenario: Round 2 feedback is stored in a sidecar file matching the second request
    Given build-writes-run-record: the witness driver is available
    When build-writes-run-record: Build runs the "round-two-feedback" witness
    Then build-writes-run-record: round 2 feedback names a sidecar file whose sha256 matches and whose bytes equal the feedback in the second request input

  Scenario: A stopped Build closes with outcome, error_class and sanitized first_error
    Given build-writes-run-record: the witness driver is available
    When build-writes-run-record: Build runs the "stopped-build" witness
    Then build-writes-run-record: run_end outcome and error_class match result.json and first_error is one line without the checkout path

  Scenario: A resume records parent lineage and a parked wait
    Given build-writes-run-record: the witness driver is available
    When build-writes-run-record: Build runs the "resume-parked" witness
    Then build-writes-run-record: the resumed run record starts with parent set to the stopped Build id and includes a wait event of kind "parked"
