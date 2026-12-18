Feature: External Build goal checking and bounded no-progress recovery
  This feature exercises actual external Build execution through the Claude Code adapter and fake runtime subprocess, verifying complete unmet feedback, one fresh recovery conversation on persistent unchanged inaction, bounded no-progress stop, interruption custody, protected file custody, usage accounting, and independent final verification and Review.

  Scenario: Red-to-green recovery after unchanged inaction preserves complete unmet feedback and lands
    When external-build-goal-recovery: the external build runs with:
      """
      {"Mode":"red_to_green_recovery","Actions":["write_red","noop","noop","write_green"],"Usages":[{"input":100,"cached":10,"output":20,"cost":0.125},{"input":50,"cached":5,"output":10,"cost":0.1875},{"input":50,"cached":5,"output":10,"cost":0.25},{"input":200,"cached":20,"output":40,"cost":0.25}],"WantExit":0,"WantOutcome":"landed","WantStarts":2,"WantClosed":2,"WantRounds":4,"WantPasses":2,"WantReviews":1,"WantCommits":1,"WantApp":"candidate","WantInput":440,"WantCached":40,"WantOutput":80,"WantCost":0.5,"WantCostText":"$0.5000"}
      """
    Then external-build-goal-recovery: the external build satisfies the expected outcome

  Scenario: Repeated no progress stops without success after one fresh recovery conversation
    When external-build-goal-recovery: the external build runs with:
      """
      {"Mode":"repeated_no_progress","Actions":["write_red","noop","noop","noop","noop","noop"],"Usages":[{"input":100,"cached":10,"output":20,"cost":0.125},{"input":50,"cached":5,"output":10,"cost":0.1875},{"input":50,"cached":5,"output":10,"cost":0.25},{"input":50,"cached":5,"output":10,"cost":0.0625},{"input":50,"cached":5,"output":10,"cost":0.125},{"input":50,"cached":5,"output":10,"cost":0.1875}],"WantExit":1,"WantOutcome":"no_progress","WantStarts":2,"WantClosed":2,"WantRounds":5,"WantPasses":1,"WantReviews":0,"WantCommits":0,"WantApp":"red\n","WantInput":330,"WantCached":30,"WantOutput":60,"WantCost":0.375,"WantMessage":"candidate/no_progress"}
      """
    Then external-build-goal-recovery: the external build satisfies the expected outcome

  Scenario: Interrupted external round during recovery preserves interrupt custody and exits with the signal
    When external-build-goal-recovery: the external build runs with:
      """
      {"Mode":"interrupted_round","Actions":["write_red","noop","noop","interrupt"],"Usages":[{"input":100,"cached":10,"output":20,"cost":0.125},{"input":50,"cached":5,"output":10,"cost":0.1875},{"input":50,"cached":5,"output":10,"cost":0.25},{"input":0,"cached":0,"output":0,"cost":0}],"WantExit":143,"WantStarts":2,"WantClosed":2,"WantReviews":0,"WantCommits":0,"WantApp":"red\n","WantMessage":"candidate/interrupted"}
      """
    Then external-build-goal-recovery: the external build satisfies the expected outcome

  Scenario: Passing external control lands in one conversation with usage accounting and independent Review
    When external-build-goal-recovery: the external build runs with:
      """
      {"Mode":"passing_control","Actions":["write_green"],"Usages":[{"input":120,"cached":20,"output":30,"cost":0.125}],"WantExit":0,"WantOutcome":"landed","WantStarts":1,"WantClosed":1,"WantRounds":1,"WantPasses":1,"WantReviews":1,"WantCommits":1,"WantApp":"candidate","WantInput":140,"WantCached":20,"WantOutput":30,"WantCost":0.125,"WantCostText":"$0.1250"}
      """
    Then external-build-goal-recovery: the external build satisfies the expected outcome

  Scenario: Protected file mutation during external recovery stops with baseline changed
    When external-build-goal-recovery: the external build runs with:
      """
      {"Mode":"protected_mutation","Actions":["write_red","noop","noop","tamper_protected"],"Usages":[{"input":100,"cached":10,"output":20,"cost":0.125},{"input":50,"cached":5,"output":10,"cost":0.1875},{"input":50,"cached":5,"output":10,"cost":0.25},{"input":50,"cached":5,"output":10,"cost":0.0625}],"WantExit":1,"WantStarts":2,"WantClosed":2,"WantReviews":0,"WantCommits":0,"WantMessage":"candidate/baseline_changed"}
      """
    Then external-build-goal-recovery: the external build satisfies the expected outcome
