# Stop a Build whenever any check fails

Slug: kogen-build-no-excused-checks
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop a Build whenever any check fails

Slug: kogen-build-no-excused-checks

### Problem
A Build can commit a change although a check fails. When a check fails, it is run again on the candidate and on the old base; it is then counted as passed if the second run passes, or, when the Intent names neither the check nor its files, if the base run fails too, for any reason. Tried on a throwaway project: a check that fails because of the change, and fails on the base for something unrelated, ends with the Build reporting landed and the broken file committed. On 30 Dec 2026 such a Build (59f50075), once resumed, committed a kogen-shaping change that fails many tests, and it was pushed to main. A second run that passes forgives the first failure in the same way.

The owner: "whole purpose of Kogen is that a change CAN'T POSSIBLY LAND IF IT DOESN'T PASS ALL THE CHECKS".

### Need
A Build commits only when every configured check has passed on exactly the content being committed. A failing check is a failing check: it is not run again to get another answer, not compared with the base to forgive it, and never shown as passed. The builder gets the failure to repair, as for any other failed check, and a Build that cannot make all checks pass ends without a commit, naming the failing checks. This holds for resumed and corrected Builds too: a saved pass that rests on a forgiven failure is not a pass, so the checks run again before any review or commit. No result or evidence reports a check as excused or unreliable.

Stays: the baseline run before the Build and what it shows, running setup before checks, and reuse of a result that really passed on the same content. The record of earlier Builds stays readable.

This replaces the request kogen-build-excuse-only-same-failure, which narrowed the forgiving rule instead of removing it.

### Acceptance
1. A test tries to land a change whose check fails on the candidate and also fails on the base: no commit is made and the Build names the check.
2. A test tries the same with a check that fails once and would pass on a second run: no commit is made unless a later builder round passes all checks on the final content.
3. Resuming a saved Build whose pass forgave a failure runs the checks again, and with the check still failing ends without a commit.
4. A Build in which every check passes commits as today.
