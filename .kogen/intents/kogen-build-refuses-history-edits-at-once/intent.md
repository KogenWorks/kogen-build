# Refuse edits to earlier Intents' files at once

Slug: kogen-build-refuses-history-edits-at-once
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Refuse edits to earlier Intents' files at once

Slug: kogen-build-refuses-history-edits-at-once

### Problem
A Build may not change files that belong to an earlier Intent, including its step files and drivers under features/steps. The builder is not stopped or told when it edits one. Kogen notices only after the building is over and then ends the Build with "history_changed", so all of its work is lost. On 30 Dec 2026 the Build of kogen-build-only-three-providers ended this way twice, about 15 to 20 minutes each, on the same three files.

### Need
- When the builder tries to write or change a file of an earlier Intent that the approved Intent does not allow, the write is refused at once, with a message that names the owning Intent, and the Build goes on.
- The builder is told from the start that these files cannot be changed.
- A change made another way, for example by a shell command, still ends the Build at the end, as today.
- Files the approved Intent allows, by naming them as protected files it edits or by retiring them, behave as today.

### Acceptance
1. A builder write to an earlier Intent's step file under features/steps is refused at the moment of the write, the file stays unchanged and the Build continues.
2. The refusal names the Intent that owns the file.
3. The builder's instructions say that files of earlier Intents cannot be changed.
4. An edit that the approved Intent allows still succeeds, and all existing tests pass.
