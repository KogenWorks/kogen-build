# kogen-build

Kogen's implementation workflow: `kogen intent build`, `resume` and `recover`.

It is a component of [Kogen](https://github.com/KogenWorks/kogen), which pins an exact version of it and assembles the `kogen` program.

## Standalone developer Build command

Clone the repository and enter it:

```sh
git clone https://github.com/KogenWorks/kogen-build.git
cd kogen-build
```

Build the entry point from this module, without an assembled `kogen` executable:

```sh
go build -o kogen-build ./cmd/kogen-build
./kogen-build build --project /path/to/checkout --slug my-intent
./kogen-build resume --project /path/to/checkout --id BUILD_ID
```

The command uses the existing provider configuration and credentials. Where verification
uses Kogen's Node, Quint or Cucumber tools, supply their existing paths via `KOGEN_NODE`,
`KOGEN_QUINT` and `KOGEN_CUCUMBER` (the latter is the `node_modules` directory).
Approval, independent review, verification, commit, interruption and resume remain the
ordinary Build behavior. Human progress and diagnostics go to stderr. Stdout is one JSON
object, also on refusal or stop:

- `exit_code`: integer phase exit code, also used as the process exit status.
- `branch`: current symbolic branch, or an empty string for detached HEAD.
- `tree`: candidate Git tree identity (checkout tree on a pre-run refusal).
- `checks`: ordered project check records from the latest verification pass, each with
  `name`, `command`, `status` and `output`; `[]` when no pass ran.
- `error`: null on success, otherwise an object with string `category`, `kind` and
  `message` when the phase reports a structured error.

## Packages

- `build`: the builder rounds, native and external executors, working context, verification gates, the independent review and repair stage, the commit stage, checkpoints, resume and recovery.
- `consumes/`: one test suite per Kogen dependency (kogen-coordinator, kogen-executor, kogen-loop, kogen-review, kogen-verification) stating exactly what `build` and `cmd/kogen-build` rely on from that producer, at the version `go.mod` pins; `consumes/README.md` holds the inventory. `contract/` states what this module provides.

Before Review, an external builder that declares images gets its green candidate back with each approved picture of a `kogen-design-reference` entry and the kept capture of that pass, for at most three green trees of a Build ([design comparison](build/design_comparison.go)). Review starts when one round opened both files of every pair and left the tree as it was; two rounds on an unchanged tree that do not stop the Build as `design_comparison_missing`.

A Build is a screen Build when its approved Intent has a `kogen-design-reference` block and its start commit holds an executable `scripts/screen` ([screen Build](build/screen.go)). Its opening message has one `scripts/screen <capture> <picture> <output folder>` line for each reference in place of the acceptance command, so the builder looks at the screen through that script alone. When the Intent's Acceptance list names no file of the steps folder, the start commit's files under `features/` and `scripts/screen` are protected too; files may be added. When the approval records no scenario result, the acceptance runs once, after the first green pass, on the start commit with the Intent's approved files; if every scenario passes there the Build stops as `acceptance_passes_on_base`.

`build` owns the native builder’s instructions in [goal-builder.md](build/prompts/goal-builder.md) and its [goal check](build/goal.go). After each turn, Build reports unmet checks back to the model. The builder can call `report_blocker`. Only verification can establish success.

The independent review and repair itself (the native and the external-executor reviewer: review, resume, the review loop, verdict evaluation and the review tool conversation) is the `review` package of kogen-review, with a narrow contract: `build` adapts its state to the review's input (the saved candidate, the exact approved Intent, the verification evidence, the permitted tools and the review checkpoint) and serves the review's `Env`; the review makes its own material from that input and returns its verdict, findings and repairs (`build/host.go`). The outer routing (verify → review → repair → commit, and the resume across those steps) is the `route` package of kogen-coordinator, which drives the Build's phases through `route.Steps` (`build/route.go`); `build` keeps its implementation loop and feedback policy. The persisted Build state and the run record are `build`'s own; what `build` and the review share is the `core` package of kogen-executor (token totals, the review record, an executor's state) and kogen-review's review material, which `build` keeps in the review's working window; `build` re-exports them under its own names. An external builder's structured submission (`SubmissionSchema`, `build/policy.go`) is the Build's own and reaches its executor as the task's schema.

## Testing

Run `make check` as the one command before finishing a change.

Use Go 1.27.2 (as specified in `go.mod`) and Node.js 24 with npm. From a public clone, install the real Cucumber tools used by some tests:

```sh
npm ci --prefix testdata/tools/cucumber
```

Then run:

```sh
go build ./... && go vet ./... && go test -race ./...
```

For inquiries, contact contact@kogen.dev.

The [history audit](docs/public-history-audit.md) lists historical findings for an owner to review; it does not change Git history.

The `build` package's tests start many git processes, so `TestMain` (`build/main_test.go`) runs them in up to four processes of the test binary (`runtime.NumCPU()/3`); a run with a `-run` pattern, a profile, `-update` or another non-plain flag runs in one process, as does a host with fewer than six CPUs. On a 12-CPU host `go test -count=1 ./build` took 77 s split and 122 s in one process.

Go's test cache answers for a package whose inputs did not change. It keys on the modification time of every module file a test opens, so the `build` tests read their goldens through `readGolden` (`build/golden_read_test.go`), which embeds them and keys on their content.

### Golden files

Some tests compare their output with recorded golden files under `build/testdata`. To rewrite every golden from the current code's output, run:

```sh
go test ./... -update
```

`-update` is a flag of the tests only; the `kogen` program has no such option. Use it only when a change deliberately changes a golden's recorded output, or to regenerate the goldens on a combined tree after a merge or cherry-pick conflict in them. Then review the goldens' diff (the frozen goldens, such as `context-external-golden.json`, `reviewretry/*.wire.json` and `named-feedback-compat.json`, must not change without deliberate intent) and run the full checks above without the flag. It is never a way to make an unexplained failure pass.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).

## Native continuation evidence for fleet workers

`kogen-build` maintains the native adapter; it does not schedule fleet work. Prepare
without provider credentials, reservation, queue changes, or checkout edits:

```sh
./kogen-build prepare-continuation --project /path/to/checkout --id BUILD_ID --binding binding.json
```

`binding.json` is an object with string fields `host`, `claim`, `attempt`,
`request_revision`, and `request_hash`. These are non-secret caller identities,
not credentials or native approval identities. Preparation merely echoes them.
The ordinary JSON envelope includes `continuation` (also on refusal); successful
preparation exits with zero, a native hold with one and the native structured
category/kind/message. Diagnostics remain on stderr. Existing build/resume output
is unchanged. There is no standalone fleet execution authority switch: standalone
execution remains `resume`.

The typed library entry points on `build.ResumeInput` are:

```go
PrepareContinuation(ctx context.Context, s *sys.Session, binding build.ContinuationBinding) (build.ContinuationPlan, error)
ExecuteContinuation(ctx context.Context, s *sys.Session, plan build.ContinuationPlan, fresh build.ContinuationBinding, admit func(context.Context, build.ContinuationPlan, build.ContinuationBinding) error) (int, error)
```

Preparation returns evidence even on native refusal. `held_reason` is the native
refusal detail, not the optimistic inspect `resume_status`; inspect facts remain
available but are not continuation authority. The plan identifies the requested
Build, slug, checkout root, current and saved device/inode identity, saved candidate
and currently observed candidate tree, source start, saved approval and approved
contract, exact checkpoint bytes, stage, binding, and remaining roles/checks.
`approval_sha256` hashes saved approval bytes; `current_approval_sha256` hashes
current bytes when readable. `contract_sha256` is the approved baseline's
`project.Hash`, retained from that approval, not a fleet request hash. A malformed
or missing checkpoint yields only observed evidence. Empty work lists are arrays.

The remaining roles are in native order: builder continuations can need build then
review; resumed review routing can need review; commit-failed and already-landed
checkpoints need neither. Remaining configured check commands retain configuration
order, omitting only native ledger reuse or the native commit-failed/already-landed
no-rerun route. Reuse is tree/environment-bound, not a waiver for later edits.
These commands do not replace native acceptance/model gates, scoped-stage custody
and ordered stage gates, whole-Intent verification, independent review and repair,
or finishing/commit checks. Checkpoint identity binds the saved stage progress,
source provenance and custody; the adapter revalidates these through native resume.

Execution acquires the ordinary Build lock, revalidates native custody, and compares
the entire prepared evidence and fresh binding before admission or a new run. A
missing callback, stale plan, changed binding, native hold or callback refusal causes
no execution or evidence repair. The callback runs under that same lock, before any
new run or paid request. The trusted worker **must freshly validate and consume its
fenced claim**, ownership, host, attempt, revision/hash, and ordinary provider and
finishing admission there, including rejecting duplicate attempts that previously
stopped before landing. An echoed binding or plan is not authorization. Callback
errors are held pre-execution refusals. Native execution retains the lock without
a release/reacquire gap, uses supported resume, and reports ordinary exit/error and
`Outcome`; it never bypasses provider login, verification, review or commit gates.

The private fleet retains scheduling, policy, accounts, credentials, provider choice
and landing policy. This adapter transfers no checkout, rebinds no inode, reconstructs
no work and changes no customer records. The sponsors row remains held and its
separate unusable-checkout reconstruction item is not resolved or delivered here.

## Corrected-candidate continuation of a no_progress Build

When a Build stopped as `no_progress` and its saved candidate has since been corrected in the
checkout under the same approved Intent, plain Resume refuses the changed candidate tree. The
corrected-candidate continuation is a separate, explicit operation for exactly that case; it never
infers correction authority, and plain Resume, definite commit-failure Resume, already-landed
handling, the other stop reasons and protected-contract Recover keep their existing behavior. No
standalone CLI mode, flag, environment variable or setting is added. The typed library entry points
on `build.ResumeInput`, beside the continuation adapter above, are:

```go
PrepareCorrection(ctx context.Context, s *sys.Session) (build.CorrectionPlan, error)
ExecuteCorrection(ctx context.Context, s *sys.Session, plan build.CorrectionPlan) (int, error)
```

`CorrectionPlan` has string fields `BuildID`, `Slug`, `Root`, `Start`, `Stage`, `HeldReason`,
`CheckpointSHA256`, `ApprovalSHA256`, `ContractSHA256`, `SavedCandidateTree`, `CorrectedTree` and
`ChangedPaths` (a never-nil `[]string`), serialized as their snake_case. `SavedCandidateTree` is the
checkpoint's saved candidate tree; `CorrectedTree` is the checkout's current candidate tree computed
with private Git objects; `ChangedPaths` lists the paths between them.

Preparation is model-free and has no effect: no run, provider request, check, checkout write or
commit. It returns the plan even on refusal, with `HeldReason` holding the refusal detail (empty when
the correction is acceptable) and a non-nil error that is the same structured refusal; known saved
identities are still filled. It reuses the native resume preflight for custody (original Build ID,
exact checkpoint bytes, start commit equals HEAD, exact saved approval bytes, protected baseline
digests and configuration, saved Intent text, checkout identity and run/index paths, and staged index
custody including the allowed stat-cache refresh), replacing only the saved-candidate-tree equality
check. A Build whose recorded outcome (`result.json`) is not `no_progress` is refused already at
preparation. A change to any protected-baseline path, or any changed path under `.kogen/` outside the
ignored `.kogen/local/` state, is refused; protected-contract recovery stays on `recover`.

Execution takes the ordinary Build lock, re-observes everything, and refuses before any effect unless
the re-observed plan equals `plan` exactly (a substituted, unknown or changed corrected tree is
refused). It then starts one new run bound to the original Build and runs fresh setup, the whole
original acceptance, every configured check and the model gate on the corrected tree, a fresh
independent review, verification of any review repair, and the commit of only the exact tree that
passed verification and review. No earlier green pass or check ledger entry of another tree
authorizes anything, and the continuation does not start builder rounds: a corrected candidate that
fails any original scenario or configured check stays uncommitted (edits left in place, HEAD
unchanged, no review started, no provider request). The original checkpoint, failed attempt,
candidate evidence and run directory are preserved unchanged; the new run's record names the original
Build ID and the corrected tree. A completed continuation is never repeated: executing the same plan
again after landing creates no further commit, run or provider request. It returns the phase exit
code (0 landed, 1 refusal or stop) and an error for a refusal or stop.

## Safe reconstruction of the held Problem20 consumer

`reconstruct` and `reconstruction` are two further standalone modes. They serve exactly one
held consumer, Stack Menu Problem20 (queue item `bb13338f-045e-4853-8cc4-90ec80dc8b4f`, version 18,
accepted request `queue-request-bb13338f-045e-4853-8cc4-90ec80dc8b4f` revision 3 with SHA-256
`ee87cf09b602ba3eec64112ecf8e85bbf1d539864308a2ab542ac467a9202cb4`); another queue item or
obligation is always held. There is no generic reset or automatic retry. No provider,
credential or network access is used.

```sh
./kogen-build reconstruct --project /path/to/checkout --evidence evidence.json --archive /abs/new/archive [--stop-after preserved|fenced]
./kogen-build reconstruction --project /path/to/checkout --item bb13338f-045e-4853-8cc4-90ec80dc8b4f
```

`reconstruction` is a read-only readback: it never creates, fences or archives anything.
`--archive` must be an absolute path that does not exist (a replay ignores it). `--stop-after`
ends a run right after the named phase is durable, as a crash would (state `interrupted`), so
that interruption can be observed. Flags of one mode are refused with exit 2, naming the input.
Stdout is the ordinary JSON envelope extended with a `reconstruction` object, also on a hold.
Exit status and `exit_code`: 0 for a created reconstruction, a replay of it or a readback of a
created one; 1 for held, interrupted or a readback of an item with no recorded reconstruction;
2 for usage. A hold carries a non-null `error`. Progress goes to stderr.

The evidence file is a JSON object supplied by the caller (this repository has no queue or
fleet store). An absent or uncertain value is unproven:

- `queue_item` {`id`, `version`}, `obligation`, `owner` (who holds the obligation), `request`
  {`document`, `revision`, `sha256`} (the original accepted request), `current_request`
  {`revision`, `sha256`} (what the queue holds now), `baseline` {`head`}.
- `prior`: `attempts` (ids), `builds` (each `id`, `receipt_sha256`, `candidate_tree`, the retained
  receipt file `path`, absolute or relative to the evidence file, and `copy_sha256`, the SHA-256
  of that file's bytes) and `spend` (any JSON value).
- `effects` {`publication`, `external`}: each must be `none`. `owners`: the live native owners,
  processes or custody holders (each with a `name`); an empty list proves none. `custody`
  {`generation`, `revoked`}: the old generation and whether its single-writer custody is revoked.
- `claims` {`landed`, `deployed`, `accepted`, `reused_gates`}: any assertion of landing,
  deployment, acceptance or of an old Build, check or Review result satisfying a gate is refused.

Before anything is written the route is held, with `reason`, `owner` (the first live owner, else
the evidence `owner`) and a `next_action`, when the identity is not Problem20, an effect is not
proved `none`, an owner is live or unproved, the custody is not revoked, the queue's current
request differs from the original, `baseline.head` is not the checkout's HEAD, a retained receipt
is absent or does not hash to `copy_sha256`, prior attempts, builds or spend are absent, any claim
is present, the ordinary Build lock of the checkout is held by another process, or a different
reconstruction is already recorded for the queue item (a duplicate reconciliation). A hold writes
no archive, record, attempt or wake.

An eligible run has three durable phases, each safe to find already done on a rerun: **preserve**
(a new archive with byte-identical copies of every retained receipt and of the evidence file and
a manifest; it is never modified afterwards), **fence** (the old generation is recorded as fenced
and a new, unique generation is allocated) and **create** (exactly one fresh attempt, bound to the
original request revision, hash and baseline, and exactly one wake for it). The record is
`.kogen/local/reconstructions/<queue-item>-<evidence-sha256>.json`, written atomically. A rerun
with the same evidence continues from the last durable phase, and after creation reports the
same attempt and wake without a new attempt, wake or archive. A rerun with different evidence
bytes for an item that already has a recorded reconstruction is held and changes nothing.

The `reconstruction` object has `state` (`created`, `held`, `interrupted` or `absent`; an absent
readback has only `state`, `attempts` and `wakes`), `queue_item` (always `held`), `obligation`,
`request`, `baseline`, `archive`, `prior` (`receipts` with their resolved paths, `attempts`,
`spend`, all verbatim), `generation` {`old`, `new`}, `attempts` and `wakes` (empty until
created), `gates` (`admission`, `shape`, `build`, `checks`, `review`, each `pending` for the fresh
attempt), `landing`, `deployment` and `acceptance` (each `not_observed`: the route never sets
them), `owner`, `next_action` and, for a hold, `reason`. The route does not run Shape, Build,
checks, Review, landing or deployment; those remain the ordinary pipeline's job, and no old
Build, check or Review result satisfies a gate of the fresh attempt. The original queue item and
Problem20 stay held, and nothing is deleted, replaced or reset.

## Permitting lint silences and configuration edits

Build refuses candidates that add lint-silencing comments or edit lint configuration files
unless the approved Intent explicitly permits them. Only standalone sentences in the approved
Intent's prose are honored:

- `This change silences <Rule> in <path>: <reason>.` permits adding a silence for `<Rule>` in
  exactly `<path>`.
- `This change edits the lint configuration <path>: <reason>.` permits adding, changing or
  deleting the lint configuration file `<path>`.

A line in any other file, in a comment or in a finish message permits nothing, and a line with
a mistake permits nothing.

## Repairing a failing setup

A `commands.setup` command that fails before the builder starts stops the Build as
`environment/setup_failed`. An Intent that carries this standalone line, outside code blocks,
repairs that failure through a Build instead:

    This change repairs setup: <reason>.

The builder then works on the tree as it is, with the failing command and its output in its brief,
and no check baseline is taken. The whole setup runs on the candidate, first in the checkout and
then in the clean copy the checks run in. While a command fails in the checkout, no fixer, check,
acceptance or one-time proof runs; while one fails in the clean copy only, no check or one-time
proof runs. Either way the failure goes back to the builder as an unmet item. A builder that stops with it still failing ends the Build
as `candidate/setup_still_fails` and nothing is committed. When setup passes at the start the line
changes nothing.

## Retiring historical material

To authorize deletion, put standalone affirmative sentences in the approved Intent's prose,
one per target (not in code). Supported wording is:

- `This change retires Intent other.` for its tracked Intent subtree and owned steps and drivers.
- `This change retires the acceptance scenarios of Intent other.` for its acceptance file.
- `This change retires features/steps/other__steps.js.` for exactly that repository-relative file.
- `This change retires all earlier Intent folders.` for every tracked file in the Intent folder of
  every earlier Intent, not their steps or drivers, which stay protected after the folder is gone.
- `This change retires scenario Exact title of Intent other.` for a scenario; its acceptance file
  may be deleted only when every scenario in that file is named for retirement.

Name the material in the request and carry it into the approved Intent. Retirement authorizes
only deletion, not edits or changes to the current approved baseline. Unnamed history remains
protected.
