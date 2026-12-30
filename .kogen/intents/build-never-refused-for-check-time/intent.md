# Stop refusing Builds for slower checks

Slug: build-never-refused-for-check-time
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop refusing Builds for slower checks

Slug: build-never-refused-for-check-time

### Problem

Since the change "Stop a Build that makes a check clearly slower", a Build compares how long its checks take before and after its change, reruns them, and may refuse to land. It is not proven: in a replay it added about 74 seconds per Build, refused 2 of 9 compared commits (one through noise), and caught 1 of 3 known slowdowns.

### Need

A Build is no longer refused, sent back for repair or lengthened because of how long its checks take. Every other check result counts as before. Notices about slower checks that stop nothing stay as they are.

### Acceptance

1. A change that adds 8 seconds of waiting to a 20 second check lands with no repair and no extra check run.
2. All existing checks pass in every repository this changes, and the released Kogen behaves this way.
