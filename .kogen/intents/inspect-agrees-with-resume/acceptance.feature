Feature: Inspect agrees with resume on external review refusals

  This feature verifies that published inspect facts and checkpoint refusal
  readback agree with resume for stopped Builds at an external reviewer stage.

  Scenario: Blocked external review is reported as unsupported with the resume refusal reason
    Given inspect-agrees-with-resume: the witness driver is available
    When inspect-agrees-with-resume: the witness runs "blocked-external-review"
    Then inspect-agrees-with-resume: facts report resume_status "unsupported", completion excludes the Build from resume, and the checkpoint refusal matches resume

  Scenario: External review without a complete green pass or with unreadable state matches resume refusal
    Given inspect-agrees-with-resume: the witness driver is available
    When inspect-agrees-with-resume: the witness runs "missing-base-and-unreadable-state"
    Then inspect-agrees-with-resume: the checkpoint refusal for each case matches the resume refusal detail

  Scenario: Resumable external review with a complete green pass stays potentially_available
    Given inspect-agrees-with-resume: the witness driver is available
    When inspect-agrees-with-resume: the witness runs "resumable-external-review"
    Then inspect-agrees-with-resume: facts report resume_status "potentially_available", completion includes the Build in resume, checkpoint refusal is empty, and resume lands
