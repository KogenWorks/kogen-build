# Prove a setup repair without ignored files

Slug: prove-setup-repair-without-ignored-files
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Prove a setup repair without ignored files

Slug: prove-setup-repair-without-ignored-files

### Problem

A request with the line "This change repairs setup" lets a Build start on a repository whose setup fails. The repaired setup is then judged on a copy that also gets the checkout's git-ignored files. A builder that writes an ignored file which makes setup pass can land a change whose setup still fails on a fresh clone. A probe on 28 December did exactly this: the Build exited 0 and committed only Intent files.

### Need

A Build that repairs setup lands only when setup passes on a copy of its candidate that holds none of the checkout's git-ignored files, so what passes is what a fresh clone gets. When it fails there, the builder gets the setup output and repairs it, as with any setup failure.

Builds that do not repair setup, and the copies used for other checks, stay as they are.

### Acceptance

1. In a repository whose setup fails, a builder that only writes a git-ignored file that satisfies setup does not land: the Build reports the failing setup.
2. A builder that repairs setup with committed files lands as before.
3. A Build whose setup passes at start behaves as before.
