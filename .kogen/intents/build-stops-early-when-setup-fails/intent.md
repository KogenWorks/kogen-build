# Stop a Build early when its setup fails

Slug: build-stops-early-when-setup-fails
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop a Build early when its setup fails

Slug: build-stops-early-when-setup-fails

### Problem

A Build runs the project's setup commands before its checks. When such a command fails for a reason outside the change, for example because packages cannot be fetched on that machine, the builder can edit nothing that helps. The Build still asks it again, opens a fresh conversation, asks again, and then ends as `no_progress`. That name hides the cause.

Measured over all Builds on five machines since 26 December: 7 of 13 Builds that ended as `no_progress` had failed in the first setup command within a second. They used 26 million input tokens and 127 minutes, and nobody saw that one machine could not fetch packages from 31 December 18:03 to 1 January 01:56 UTC.

### Need

- When only setup failed and the builder then answers without an edit, the Build runs the setup once more. If it still fails, the Build stops there, without a fresh conversation and without another round.
- It stops under the existing name for a failed setup and shows the command, its exit code and the first lines of its output.
- When the repeated setup passes, the Build continues as usual.
- When the builder did edit something, or when a check and not the setup failed, everything stays as it is.

### Acceptance

1. Setup fails, the builder makes no edit, setup fails again: the Build ends after that round; no fresh conversation is opened.
2. The ending names the failed setup, not `no_progress`, with command, exit code and first output lines.
3. Setup fails once and passes when repeated: the Build goes on to its checks.
4. Setup fails because of the builder's own edit and the builder corrects it: the Build goes on.
5. A failing check without edits leads to the same notices and the same ending as today.
