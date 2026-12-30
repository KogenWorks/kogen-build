# Run setup before judging a check on the base

Slug: kogen-build-base-rerun-runs-setup
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Run setup before judging a check on the base

Slug: kogen-build-base-rerun-runs-setup

### Problem
When a check fails after a Build, Kogen reruns it on the change and on an unchanged copy of the base, and excuses the failure if the base fails too. The base copy gets none of the project's setup commands, so a check that needs setup always fails there and every real failure of it is excused.

On 30 Dec 2026 the Build of kogen-shaping-resume-round in kogen-shaping broke an existing test. The test failed twice on the change and had passed on the base before the Build. The base rerun failed for a different reason: eight tests could not find a tool that the setup installs. Kogen called the check unreliable, showed "go-test: passed → passed", reviewed and committed the change. Only the final check before landing stopped it, two hours later, and the item was held.

### Need
- The rerun on the base runs the project's setup commands first, the same way they run for the change, so the base is judged with the same tools.
- When setup fails on the base copy, the base result excuses nothing: the Build does not continue on it, and the person sees that setup failed there.
- A check that was excused is not shown as passed: the result names it as failed and excused, with the candidate and base results.
- A check that truly fails now and then, on the change or on a set-up base, stops nothing, as today.

### Acceptance
1. In a project whose check passes only after a setup command, a change that breaks that check is refused.
2. In the same project, a check that also fails on the set-up base is excused and the Build continues.
3. When a setup command fails on the base copy, the Build does not continue on the strength of that base result, and the output says setup failed.
4. A Build that continued past an excused check does not list that check as "passed → passed".
5. Every check still runs, and all existing tests pass.
