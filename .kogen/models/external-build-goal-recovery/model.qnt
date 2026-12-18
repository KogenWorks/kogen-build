module external_build_goal_recovery {
  var phase: str
  var conversation: int
  var unchangedInConv: int
  var lastPassGreen: bool
  var reviewed: bool
  var rounds: int

  val MaxRounds = 6

  action init = all {
    phase' = "running",
    conversation' = 1,
    unchangedInConv' = 0,
    lastPassGreen' = false,
    reviewed' = false,
    rounds' = 0,
  }

  action roundEditRed = all {
    phase == "running",
    rounds < MaxRounds,
    rounds' = rounds + 1,
    lastPassGreen' = false,
    reviewed' = false,
    unchangedInConv' = 0,
    conversation' = conversation,
    phase' = if (rounds + 1 >= MaxRounds) "stopped_round_limit" else "running",
  }

  action roundEditGreenAndReview = all {
    phase == "running",
    rounds < MaxRounds,
    rounds' = rounds + 1,
    lastPassGreen' = true,
    reviewed' = true,
    unchangedInConv' = 0,
    conversation' = conversation,
    phase' = "landed",
  }

  action roundNoEdit = all {
    phase == "running",
    rounds > 0,
    not(lastPassGreen),
    rounds < MaxRounds,
    rounds' = rounds + 1,
    lastPassGreen' = false,
    reviewed' = false,
    if (unchangedInConv == 0) all {
      unchangedInConv' = 1,
      conversation' = conversation,
      phase' = if (rounds + 1 >= MaxRounds) "stopped_round_limit" else "running",
    } else if (conversation == 1) all {
      unchangedInConv' = 0,
      conversation' = if (rounds + 1 >= MaxRounds) conversation else 2,
      phase' = if (rounds + 1 >= MaxRounds) "stopped_round_limit" else "running",
    } else all {
      unchangedInConv' = 2,
      conversation' = conversation,
      phase' = "stopped_no_progress",
    }
  }

  action roundInterrupt = all {
    phase == "running",
    phase' = "stopped_interrupted",
    conversation' = conversation,
    unchangedInConv' = unchangedInConv,
    lastPassGreen' = lastPassGreen,
    reviewed' = false,
    rounds' = rounds,
  }

  action roundCustodyViolation = all {
    phase == "running",
    phase' = "stopped_custody",
    conversation' = conversation,
    unchangedInConv' = unchangedInConv,
    lastPassGreen' = false,
    reviewed' = false,
    rounds' = rounds,
  }

  action step = any {
    roundEditRed,
    roundEditGreenAndReview,
    roundNoEdit,
    roundInterrupt,
    roundCustodyViolation,
  }

  val NoSuccessWhileRed = (phase == "landed") implies (lastPassGreen and reviewed)
  val BoundedConversations = conversation >= 1 and conversation <= 2
  val NoReviewWhileRed = reviewed implies lastPassGreen
}
