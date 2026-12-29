# Kogen build unreliable test rerun

Slug: kogen-build-unreliable-test-rerun
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### kogen-build-unreliable-test-rerun

### Problem
On `origin/main`, `kogen-build` runs configured checks once before Build (baseline) and once after Build (candidate). If a flaky or timing-sensitive test passes on the baseline by chance and then fails on the candidate by chance (outside the item's change), `kogen-build` treats it as a candidate failure and refuses the Build without rerunning the failing check on the candidate or on the base.

### Need
When a configured check fails after Build in `kogen-build` (even if it passed in the initial baseline), `kogen-build` must rerun the failing check on the candidate and on the unchanged base commit.
- If the failing check passes when rerun on the candidate, or also fails on the unchanged base (not caused by the change), the Build must continue instead of being refused, and the unreliable test must be recorded in the Build output/evidence so it can be filed once as its own issue.
- If the failing check consistently fails on the candidate and passes on the base (caused by the change), the Build must still stop and refuse the candidate.
- No check may be skipped or silenced.

### Acceptance
- A Build where an unrelated check fails once on the candidate but passes on rerun (or also fails on the base) is not refused and proceeds.
- Evidence of the unreliable test (check name, candidate and base results) is recorded in the Build result.
- A Build where a check fails on the candidate on rerun and passes on the base still stops and refuses the candidate.
- All configured checks still run; none are skipped or silenced.
