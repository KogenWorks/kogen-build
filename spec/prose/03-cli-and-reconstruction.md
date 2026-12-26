# Standalone CLI and Problem20 Reconstruction

## Standalone CLI usage refusals (`@CLI-1`)

`cmd/kogen-build` prints one JSON envelope on stdout and exits `2` (`exit_code: 2`, `error.category: "usage"`, `error.kind: "invalid_arguments"`) for missing mode, unknown mode, missing required flags (`--slug`, `--id`, `--binding`, `--evidence`, `--archive`, `--item`), mode-inappropriate flags (`--id` on `build`/`reconstruct`/`reconstruction`, `--slug` on non-`build`), relative `--archive`, invalid `--stop-after`, and malformed `--binding` JSON.

## Standalone `prepare-continuation` readback (`@CLI-2`)

`cmd/kogen-build prepare-continuation` returns the JSON envelope with `continuation` populated (exit `0` when eligible; exit `1` with structured `error` and `held_reason` on native hold) without writing any Git objects to `.git/objects` or creating a run directory.

## Standalone `build` JSON envelope (`@CLI-3`)

`cmd/kogen-build build` runs end-to-end against a loopback provider, printing one JSON envelope on stdout with `exit_code: 0`, `branch`, `tree`, `checks`, and `error: null` on landing, and `exit_code: 5` with `error.category: "intent"` and `error.kind: "not_approved"` on an unapproved Intent.

## Problem20 reconstruction holds and absent readback (`@CLI-4`)

`cmd/kogen-build reconstruct` exits `1` with `reconstruction.state: "held"`, non-null `error`, `reason`, `owner`, and `next_action`, writing no archive or record, when:

- the queue item identity is not Problem20,
- `effects.publication` or `effects.external` is not `"none"`,
- `owners` is absent or contains a live owner,
- `custody.revoked` is not `true`,
- `current_request` or `baseline.head` does not match,
- a retained receipt file hash does not match `copy_sha256`,
- any truthy flag is present in `claims`.

`cmd/kogen-build reconstruction` on an item with no durable record exits `1` with `reconstruction.state: "absent"`.

## Problem20 phased durability, completion, idempotency, and duplicate hold (`@CLI-5`)

Running `reconstruct` with `--stop-after preserved` then `--stop-after fenced` exits `1` each time with `reconstruction.state: "interrupted"` and durable records under `.kogen/local/reconstructions/`. Completing `reconstruct` exits `0` with `state: "created"`, a complete archive (`evidence.json`, `receipts/`, `manifest.json`), a fresh generation distinct from `old`, exactly one attempt and one wake, all `gates` `"pending"`, and `landing`, `deployment`, and `acceptance` `"not_observed"`. Replaying with identical evidence exits `0` returning the exact same attempt and wake without creating a second attempt or archive; replaying with different evidence bytes for the same item is held (`exit 1`) as duplicate reconciliation without altering the existing record.

## Problem20 readback and tampered-archive refusal (`@CLI-6`)

`cmd/kogen-build reconstruction` on a created item exits `0` returning the created report read-only without modifying checkout files or reconstruction records. If a preserved archive file is tampered with while a reconstruction is interrupted, rerunning `reconstruct` holds (`exit 1`) instead of continuing or overwriting the archive.
