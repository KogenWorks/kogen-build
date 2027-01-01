module setupStop {
  var setupOnlyRed: bool
  var repeatedAndFailed: bool
  var stopped: bool
  var askedAfterStop: bool

  action init = all {
    setupOnlyRed' = false,
    repeatedAndFailed' = false,
    stopped' = false,
    askedAfterStop' = false,
  }

  action edit(setupFails: bool): bool = all {
    not(stopped),
    setupOnlyRed' = setupFails,
    repeatedAndFailed' = false,
    stopped' = false,
    askedAfterStop' = askedAfterStop,
  }

  action answerWithoutEdit(repeatFails: bool): bool = all {
    not(stopped),
    setupOnlyRed' = and(setupOnlyRed, repeatFails),
    repeatedAndFailed' = and(setupOnlyRed, repeatFails),
    stopped' = and(setupOnlyRed, repeatFails),
    askedAfterStop' = askedAfterStop,
  }

  action done = all {
    stopped,
    setupOnlyRed' = setupOnlyRed,
    repeatedAndFailed' = repeatedAndFailed,
    stopped' = stopped,
    askedAfterStop' = askedAfterStop,
  }

  action step = any {
    nondet fails = Set(true, false).oneOf()
    edit(fails),
    nondet fails = Set(true, false).oneOf()
    answerWithoutEdit(fails),
    done,
  }

  // invariant: stopsExactlyWhenTheRepeatedSetupFails
  val stopsExactlyWhenTheRepeatedSetupFails = stopped == repeatedAndFailed

  // invariant: noRequestAfterTheStop
  val noRequestAfterTheStop = not(askedAfterStop)
}
