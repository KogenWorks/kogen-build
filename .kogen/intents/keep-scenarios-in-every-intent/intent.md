# Keep Gherkin scenarios in every Intent

Slug: keep-scenarios-in-every-intent
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep Gherkin scenarios in every Intent

Slug: keep-scenarios-in-every-intent

### Problem

Since 28 December a request that already has Problem, Need and Acceptance becomes the Intent with no scenarios and no model ("Model: not applicable — the request is the whole contract"). Of 182 Intents added since 28 December 05:00 UTC in studio, factory, kogen-shaping, kogen and kogen-build, 10 hold a scenario (studio 5 of 99, factory 1 of 46, kogen-build 0 of 8) and none holds a Quint model. The Build then records acceptance as passed with zero scenarios. Nothing runs the request's Acceptance lines: the proof is the tests the builder chose to write, the project's checks and a reviewer model reading the request. Owner, 28 December: "we did not want to remove Quint and Gherkin from intents".

### Need

Every Intent that a Build lands holds Gherkin scenarios that were run, and a Quint model when the request has state, order or concurrency. The Build's own low-cost builder writes them once, from the request's numbered Acceptance, inside the same Build: no separate shaping pass, no drafted reference implementation, no wrong implementations, no extra review rounds. The request section of the Intent stays byte for byte as today, and shaping such a request stays as fast as today and uses no model. What the header lines of the Intent say may change if the builder needs it.

The Build proves the scenarios: they all pass on the finished change and at least one fails on the code the Build started from. A removal is proven the same way (the removed thing is gone). When the request says behaviour must stay as it is (a pure restructuring), the feature file quotes that sentence in a comment, its scenarios pass on both, and the reviewer judges that the quote supports it. Scenarios drive the product the way its user does and check what it does; searching source text or calling an existing test by name does not count. Failing on the old code only because a new internal name does not exist yet does not count either.

A Build refuses to land an Intent with no scenario, and says so in plain words. What a Build already checks stays, and the reviewer goes on reading the scenario file. All of this belongs to the Build in this repository.

### Acceptance

1. Building a request-written Intent lands a commit that holds, beside the unchanged request, a feature file in the Intent's folder with a scenario for each numbered Acceptance line. A line that cannot be run is named in a comment in that file with the reason.
2. The Build's output says how many scenarios ran, that they passed on the change and how many failed on the starting code.
3. Scenarios that all pass on the starting code do not satisfy the Build unless the feature file quotes the request's sentence that behaviour must not change; the builder is told why and repairs them.
4. A request with state, order or concurrency lands with a Quint model in the Intent's folder whose invariant the Build runs; otherwise a comment line in the feature file says why there is none.
5. A Build whose Intent ends with no scenario does not commit and says "no scenario", also when the request names an already proven commit and when the change only removes something. It never records acceptance as passed with zero scenarios.
