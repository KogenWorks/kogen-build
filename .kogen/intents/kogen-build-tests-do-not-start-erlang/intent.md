# Stop build tests from starting Erlang

Slug: kogen-build-tests-do-not-start-erlang
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop build tests from starting Erlang

Slug: kogen-build-tests-do-not-start-erlang

### Problem

The tests of the `build` package in kogen-build take about as long as Go's 10-minute limit on the small Linux lane host: 575 s for the package alone on one quiet processor, one test at a time (30 Dec, main cac4926); an earlier run gave 591 s. With anything else running they pass 600 s and are stopped. A longer limit is queued (kogen-build-test-check-may-take-forty-minutes); it hides the slowness and does not remove it.

Much of the time is the host's Erlang being booted again and again. Kogen reads the version of each tool it finds, and for `erl` that means starting the Erlang system, about 0.15 to 0.3 s each time on that host. The test fixtures are not Elixir projects, but the tests run with the system folders on PATH, so a host with `/usr/bin/erl` starts it in Build after Build. In 40 ordinary fixture Builds it was started 36 times. With an instant stand-in `erl` in front of the system one, those 40 Builds took 13.7 s instead of 25.8 s, and the whole `build` package took 337 s instead of 575 s, every test still passing. No single test is slow: the time is spread over about a thousand cases.

### Need

Running the tests of kogen-build does not boot the host's Erlang system for fixtures that have nothing to do with Elixir, on every host, whether or not Erlang is installed in the system folders. A test that is about Erlang or Elixir keeps behaving as it does today. Every test and sub-test that runs today still runs, with the same assertions. What a real Build does for its users does not change: only the tests are changed.

### Acceptance

1. On a Linux host that has `/usr/bin/erl`, running the `build` package's tests starts no Erlang system, except from a test that is about Erlang or Elixir.
2. On the small Linux lane host, alone on one quiet processor, the `build` package's tests pass in under 420 s with `-test.parallel=1`.
3. No test or sub-test is removed, skipped or weakened: the number that runs and passes is not lower than before the change.
4. The tests pass on a host without Erlang, as they do today.
