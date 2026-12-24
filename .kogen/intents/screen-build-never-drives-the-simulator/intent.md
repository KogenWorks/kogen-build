# Look at the screen only through scripts/screen

Slug: screen-build-never-drives-the-simulator
Model: not applicable — the change adds fixed conditions and one run-once step to the Build's linear route, with no interacting states
Acceptance:
- .kogen/intents/screen-build-never-drives-the-simulator/acceptance.feature
- features/steps/screen-build-never-drives-the-simulator__steps.js
- features/steps/screen-build-never-drives-the-simulator__driver/witness_test.go.txt

On a screen change the builder boots the simulator and runs acceptance scenarios itself, although the Build runs them afterwards. In the lab `halcyon-screen-in-10-min-20261224`, builders that could look at the screen only through one build-and-screenshot command of about 15 seconds finished their edits much sooner.

A screen Build is a Build whose approved Intent has a `kogen-design-reference` block and whose start commit holds an executable file `scripts/screen`. Its opening message replaces the `acceptance:` command line with the block quoted in the first scenario of acceptance.feature, followed by one line per design reference such as `scripts/screen taskDetail <picture> <output folder>` for a capture named `taskDetail.png`. The files that judge the builder are protected, and the acceptance is shown not to pass already on the start commit.

The acceptance, checks, capture comparison and review after the builder stay as they are. This gives up the builder's own run of the scenarios and unit tests before it finishes: a failure costs one more round. The run on the start commit shows only that the scenarios are not all passing already, not that each rejects a wrong screen. Earlier Intents are history and the unit tests stay green.

## Decisions
- Decide a screen Build from two facts only, once when the Build starts, and keep the answer in the checkpoint: the approved Intent text has a top-level kogen-design-reference block, read with the same fence rules as the design comparison, and the tree of the start commit holds scripts/screen with mode 100755. Every other Build behaves as today, with the same opening message byte for byte. (decision: D1, round 1) (constraint: A Build that is not a screen Build writes the same opening message and checkpoint bytes as today, so new state fields are absent for it) (evidence: build/design_comparison.go; build/core_state.go) (source: request)
- A screen Build's opening message carries no acceptance: command line. In its place it carries the block, then one line per design reference holding, separated by single spaces, scripts/screen, the capture name without .png, the absolute path of the cited picture under .kogen/local/knowledge/cited of the checkout, and one output folder that the Build creates under the system temporary directory, outside the checkout. All lines of a Build share that folder, and a later conversation of the same Build names it again and finds it existing. The builder's system instructions and the red-pass feedback stay unchanged. (decision: D2, round 1) (evidence: build/builder.go; build/design_comparison.go; build/prompts/goal-builder.md) (assumption: The request's one output folder is read as one folder for the whole Build) (source: request)
- When the Intent's Acceptance list names no file of the configured steps folder, every file that exists at the start commit under features/, and scripts/screen, joins the Build's protected baseline, so it is protected for the builder and for review repairs like the other protected files. New files may be added. The approval digest is computed as today, without these files. (decision: D3, round 1) (constraint: Every place that compares the recorded baseline with the project's baseline, including recovery and exact protected replacements, leaves these added paths out of the comparison) (constraint: Approved exact protected replacements stay writable, and files the approved Intent expressly retires may still be deleted but not edited) (evidence: build/build.go; build/protected_transition.go; build/recover.go; build/history.go) (source: request)
- The approval records a scenario result when the verification library's cached readiness evidence for the approved package, read through Readiness.Cached before setup or the builder runs, holds scenarios. Without such evidence, or when it is stale or holds no scenario result, the approval records none. (decision: D4, round 1) (evidence: build/build.go; go.mod) (assumption: The pinned approval file has no scenario field, so Shape's recorded results are read from its readiness evidence, and stale evidence costs one extra run on the start commit) (source: request)
- When a screen Build's approval records no scenario result although the Intent has scenarios, the Build runs the Intent's acceptance once on the start commit after the builder's first green pass, before Review and the commit, and no route commits while that run is still owed. It runs the configured setup and acceptance in a scratch copy outside the checkout that holds the start commit with the Intent's approved files and none of the candidate's, including no ignored build output of the checkout. When every scenario passes there, the Build stops without a commit with the reason acceptance_passes_on_base, naming the scenarios. A failing or unrunnable scenario there lets it continue, and a user interrupt still interrupts. The run is recorded as an event of its own with the start commit and each scenario's name and result, or why it did not run, and a resumed Build does not repeat a run that let it continue. (decision: D5, round 1) (evidence: build/route.go; build/commit.go; build/build.go) (source: request)

## Source comparison
- addressed: the two facts that make a screen Build, and every other Build unchanged; Decision D1 and the scenario needing both facts.
- addressed: opening message without `acceptance:`, the verbatim block and one `scripts/screen` line per reference with the capture name without `.png`; Decision D2 and the first two scenarios.
- addressed: protection of `features/` and `scripts/screen` for builder and review repairs, new files allowed; Decision D3 and the five protection scenarios.
- addressed: run on the start commit and `acceptance_passes_on_base`; Decisions D4 and D5 and the last four scenarios.
- addressed: the four numbered acceptance items; item 1 is the first scenario, item 2 the two builder-edit scenarios, item 3 the stop scenario, item 4 the commit after a failing start-commit scenario.
- addressed: `taskDetail.png`, `scripts/screen taskDetail` and `halcyon-screen-in-10-min-20261224` kept unchanged.

## Tests
- A screen Build of one design reference opens with the block and its script line and no acceptance line: one focused Build test in build with a stand-in builder (integration)
- An edit of an existing file under features/ or of scripts/screen ends a screen Build without a commit, naming the file: one focused Build test in build with a stand-in builder (integration)
- Every scenario passing on the start commit stops the Build as acceptance_passes_on_base: one focused Build test in build with a stand-in acceptance command (integration)
- A scenario failing on the start commit lets the Build commit and the events show that run after the first green pass: one focused Build test in build with a stand-in acceptance command (integration)
- Every other Build keeps its opening message and checkpoint bytes: the existing golden and opening message tests in build (existing)

## Proof size
A driver is needed because no existing step or fixture runs a Build of a screen project. It reuses the build package's own test fixtures through a Go overlay, as the Intent build-compares-capture-with-picture does.

## Feasibility
- none
