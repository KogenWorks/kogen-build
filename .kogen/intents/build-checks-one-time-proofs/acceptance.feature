Feature: Build checks one-time proofs

  This feature verifies that Build evaluates one-time proofs declared in
  intent.md, accepts pure-removal packages without acceptance.feature,
  enforces both kept scenarios and one-time proofs when both are present,
  and plainly refuses packages that have neither.

  Scenario: A pure removal builds and lands
    Given build-checks-one-time-proofs: the witness driver is available
    When build-checks-one-time-proofs: Build runs the "pure-removal-lands" witness
    Then build-checks-one-time-proofs: the Build lands one commit with "gone.txt" removed, no extra file kept, and the proof "gone file is absent" listed as passed

  Scenario: A failing one-time proof blocks landing
    Given build-checks-one-time-proofs: the witness driver is available
    When build-checks-one-time-proofs: Build runs the "failing-proof-blocks" witness
    Then build-checks-one-time-proofs: the Build ends without a commit and its output names the failing proof "gone file is absent" and command "test ! -e gone.txt"

  Scenario: A failing proof is given back for repair
    Given build-checks-one-time-proofs: the witness driver is available
    When build-checks-one-time-proofs: Build runs the "failing-proof-repaired" witness
    Then build-checks-one-time-proofs: the Build lands one commit with "gone.txt" removed and the second round was given the failing proof "gone file is absent"

  Scenario: Kept scenarios and one-time proofs are both checked
    Given build-checks-one-time-proofs: the witness driver is available
    When build-checks-one-time-proofs: Build runs the "mixed-scenarios-and-proof" witness
    Then build-checks-one-time-proofs: the Build does not land while the proof fails and lands once both the scenario and proof pass

  Scenario: A package with neither is refused plainly
    Given build-checks-one-time-proofs: the witness driver is available
    When build-checks-one-time-proofs: Build runs the "neither-refused" witness
    Then build-checks-one-time-proofs: the Build ends with a non-internal refusal naming ".kogen/intents/fixture/acceptance.feature"
