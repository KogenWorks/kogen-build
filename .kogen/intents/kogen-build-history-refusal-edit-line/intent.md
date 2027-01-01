# Name the edit line when history is refused

Slug: kogen-build-history-refusal-edit-line
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Name the edit line when history is refused

Slug: kogen-build-history-refusal-edit-line

Depends-on: kogen-build-refuses-history-edits-at-once

### Problem
When a Build refuses a change to an earlier Intent's file, the message names only retirement, which permits deletion. Its reader writes a next request that fails the same way.

### Need
Every such refusal, at the write and at the end of the Build, also gives the line that permits the edit, once per refused file, with that file's actual path filled in: the sentence format starts with `This change edits protected file `, followed by the refused file path, a colon, a space, `<reason>`, and a trailing period.

The line goes on its own in the next request. Retirement stays named; what is refused does not change.

### Acceptance
1. After a Build changes two earlier Intent files, the message holds both lines, each with its path.
2. The refusal of a single write holds the line for that file.
3. A request carrying those lines lets the Build edit those files.
