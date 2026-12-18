module build_names_check_failing_before_edits {
  var phase: str
  var baselineFailing: bool
  var inScope: bool
  var acceptancePass: bool
  var otherChecksPass: bool
  var preFailingPass: bool
  var repairsOnPreFailing: int
  var repairsOnCandidate: int
  var editsKept: bool

  action init = all {
    phase' = "start",
    baselineFailing' = false,
    inScope' = false,
    acceptancePass' = false,
    otherChecksPass' = true,
    preFailingPass' = true,
    repairsOnPreFailing' = 0,
    repairsOnCandidate' = 0,
    editsKept' = false,
  }

  action startAllGreen = all {
    phase == "start",
    phase' = "running",
    baselineFailing' = false,
    inScope' = false,
    acceptancePass' = false,
    otherChecksPass' = true,
    preFailingPass' = true,
    repairsOnPreFailing' = 0,
    repairsOnCandidate' = 0,
    editsKept' = false,
  }

  action startOutOfScopePreFailing = all {
    phase == "start",
    phase' = "running",
    baselineFailing' = true,
    inScope' = false,
    acceptancePass' = false,
    otherChecksPass' = true,
    preFailingPass' = false,
    repairsOnPreFailing' = 0,
    repairsOnCandidate' = 0,
    editsKept' = false,
  }

  action startInScopePreFailing = all {
    phase == "start",
    phase' = "running",
    baselineFailing' = true,
    inScope' = true,
    acceptancePass' = false,
    otherChecksPass' = true,
    preFailingPass' = false,
    repairsOnPreFailing' = 0,
    repairsOnCandidate' = 0,
    editsKept' = false,
  }

  action verifyCandidateRed = all {
    phase == "running",
    repairsOnCandidate < 3,
    nondet acc = oneOf(Set(true, false))
    nondet other = oneOf(Set(true, false))
    val prePass = if (baselineFailing) preFailingPass else true
    val inScopeRed = baselineFailing and inScope and not(prePass)
    all {
      not(acc) or not(other) or inScopeRed,
      acceptancePass' = acc,
      otherChecksPass' = other,
      preFailingPass' = prePass,
      repairsOnCandidate' = repairsOnCandidate + 1,
      repairsOnPreFailing' = repairsOnPreFailing,
      editsKept' = true,
      phase' = if (repairsOnCandidate + 1 >= 3) "candidate_failure" else "running",
      baselineFailing' = baselineFailing,
      inScope' = inScope,
    }
  }

  action verifyOutOfScopePreFailingStop = all {
    phase == "running",
    baselineFailing,
    not(inScope),
    not(preFailingPass),
    acceptancePass' = true,
    otherChecksPass' = true,
    preFailingPass' = false,
    repairsOnCandidate' = repairsOnCandidate,
    repairsOnPreFailing' = repairsOnPreFailing,
    editsKept' = true,
    phase' = "repo_pre_failing",
    baselineFailing' = baselineFailing,
    inScope' = inScope,
  }

  action verifyGreenAndLand = all {
    phase == "running",
    not(baselineFailing) or inScope,
    acceptancePass' = true,
    otherChecksPass' = true,
    preFailingPass' = true,
    repairsOnCandidate' = repairsOnCandidate,
    repairsOnPreFailing' = repairsOnPreFailing,
    editsKept' = true,
    phase' = "landed",
    baselineFailing' = baselineFailing,
    inScope' = inScope,
  }

  action step = any {
    startAllGreen,
    startOutOfScopePreFailing,
    startInScopePreFailing,
    verifyCandidateRed,
    verifyOutOfScopePreFailingStop,
    verifyGreenAndLand,
  }

  val NoRepairForOutOfScopePreFailing = repairsOnPreFailing == 0
  val DistinctOutcomePreservesEdits = (phase == "repo_pre_failing") implies (baselineFailing and not(inScope) and not(preFailingPass) and acceptancePass and otherChecksPass and editsKept)
  val RegressionIsCandidateFailure = (phase == "repo_pre_failing") implies otherChecksPass
  val InScopePreFailingCanLand = (phase == "landed") implies (acceptancePass and otherChecksPass and (not(baselineFailing) or preFailingPass))
}
