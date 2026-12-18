Feature: Build reports pre-failing repo checks without asking the builder to repair them
  This feature verifies that a Build announces configured checks already failing on the untouched tree at start and in the machine-readable result, stops with a distinct non-candidate outcome without spending repair rounds when an out-of-scope pre-failing check stays red, and preserves existing behavior for regressions, all-green repos, and in-scope check fixes.

  Scenario: Pre-failing repo check is announced at Build start without naming the passing check
    When build-names-check-failing-before-edits: a Build runs in the "start_notice" fixture
    Then build-names-check-failing-before-edits: the pre-failing check is announced at Build start without naming the passing check

  Scenario: Machine-readable result marks only the pre-failing check as failing before any edit
    When build-names-check-failing-before-edits: a Build runs in the "result_marker" fixture
    Then build-names-check-failing-before-edits: the machine-readable result marks only the pre-failing check as failing before any edit

  Scenario: Persistent pre-failing repo check ends with a distinct non-candidate outcome and keeps edits for resume
    When build-names-check-failing-before-edits: a Build runs in the "distinct_outcome" fixture
    Then build-names-check-failing-before-edits: the Build ends with a distinct non-candidate outcome and keeps edits for resume

  Scenario: Builder gets no repair round and edits no unrelated file for an out-of-scope pre-failing check
    When build-names-check-failing-before-edits: a Build runs in the "no_repair_rounds" fixture
    Then build-names-check-failing-before-edits: the builder receives zero repair rounds and edits no unrelated file

  Scenario: Check passing on untouched tree that fails after edit remains a candidate failure with repair rounds
    When build-names-check-failing-before-edits: a Build runs in the "regression" fixture
    Then build-names-check-failing-before-edits: the regression ends as a candidate failure with repair rounds

  Scenario: All-green repo carries no pre-failing notice or field and lands as before
    When build-names-check-failing-before-edits: a Build runs in the "all_green" fixture
    Then build-names-check-failing-before-edits: the all-green Build carries no pre-failing notice or field and lands

  Scenario: Pre-failing check named by the approved Intent scope is repaired by the builder and lands
    When build-names-check-failing-before-edits: a Build runs in the "in_scope_fix" fixture
    Then build-names-check-failing-before-edits: the builder repairs the in-scope pre-failing check and the Build lands
