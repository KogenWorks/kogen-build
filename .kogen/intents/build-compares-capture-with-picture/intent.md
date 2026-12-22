# Compare captures with pictures before Review

Slug: build-compares-capture-with-picture
Model: not applicable — one pending request and one counter with a fixed bound; the scenarios run every transition through a real Build
Acceptance:
- .kogen/intents/build-compares-capture-with-picture/acceptance.feature
- features/steps/build-compares-capture-with-picture__steps.js
- features/steps/build-compares-capture-with-picture__driver/witness_test.go.txt

An external builder can say that a screen matches its approved picture without having opened the two together, and today Build goes straight from a green pass to Review. After this change Build returns a green round to the same session with the approved picture and the kept capture of that pass. Review starts when one round opened both files of every pair and left the tree as it was.

This proves that both files were opened together after the last edit, below the limit of three green trees. It cannot prove how well the builder looked. Review still compares on its own.

Unchanged:
- Intents without a `kogen-design-reference` block, and entries without a kept capture of that name. Refusing a missing capture stays the task of Review.
- A builder whose executor does not declare images for the build role, and the native builder.
- The gates of a staged plan, a pass after a drifted review or a moved base, and all resume rules.
- The round limit of the executor. A comparison round counts as a round, so a Build whose last allowed round is green and still needs the comparison stops at that limit.

## Decisions
- Pin kogen-verification v0.0.0-20261222174148-b2e7abe926a3 in go.mod and go.sum, the version of commit b2e7abe926a3f1677a512b4885085ce76337af7e with kept-captures-stay-in-the-run-folder, and take each capture from the path recorded in Captures.Kept of the pass (decision: D1, round 1) (constraint: No other dependency version changes) (evidence: go.mod; build/build.go) (assumption: The version was resolved and read from the module proxy during shaping; its Acceptance has Captures.Kept and it writes the kept files beside the acceptance report in the run folder) (source: request)
- Read the entries from the top-level fenced blocks with the info string kogen-design-reference in the approved Intent text, each a JSON array of objects, and use the fields file and capture (decision: D2, round 1) (constraint: Build parses neither governs nor accepted_differences; the feedback text only names them) (evidence: build/core_state.go; build/oneproofs.go) (assumption: The block format was read in the shape package of kogen-shaping and the review package of kogen-review; this repository does not define it) (source: request)
- When an external builder's round leaves a green whole-Intent pass and an entry's capture is the name of a kept capture of that pass, do not start Review yet and return the round to the same session with the request's text, followed by the absolute path of the approved picture and of the kept capture for every such entry (decision: D3, round 1) (constraint: The approved picture is the entry's file under .kogen/local/knowledge/cited/ of the checkout) (constraint: The finish reminder of a red pass is not added to this feedback) (constraint: Only an external builder whose executor declares images for the build role is asked) (evidence: build/route.go; build/builder.go; build/executor_external.go) (source: request)
- The comparison counts when, in one round, the session reported for both files of every pair an executor_tool event with the name Read and the file in file_path, not denied, unanswered or failed (decision: D4, round 1) (constraint: Relative paths, taken from the checkout root, and symbolic links count as the file they lead to) (constraint: Files opened in an earlier round do not count) (constraint: A call rejected before the hook counts as failed, as in the progress lines) (evidence: build/executor_external.go; build/runrecord.go) (source: request)
- If the round leaves the candidate tree as it was and the comparison counted, use the green pass Build has, run no check again and start Review (decision: D5, round 1) (evidence: build/route.go) (source: request)
- If the round changed the tree, verify the tree as usual, and ask for the comparison again with the new paths after a green pass (decision: D6, round 1) (evidence: build/route.go) (source: request)
- If the tree is unchanged and a file was not opened, ask once more; the second time stop as candidate/design_comparison_missing, name the pairs with an unopened file and leave the candidate in place (decision: D7, round 1) (evidence: build/noprogress.go; build/stop.go) (source: request)
- Ask for at most three green trees of one Build, with the existing constant externalNoProgressPasses; the next green tree goes to Review without a comparison and the run log gets an event design_comparison_limit with the tree (decision: D8, round 1) (constraint: The limit also holds for an executor without a round limit) (constraint: Asking a second time for the same unchanged tree does not count as another green tree) (constraint: The count is kept in the saved Build state and left out of the checkpoint while it is zero, so a resumed Build continues it and existing checkpoints keep their bytes) (evidence: build/noprogress.go; build/core_state.go) (source: request)
- Write an event design_comparison with the tree and the pairs to the run log each time a comparison counted (decision: D9, round 1) (constraint: The tree is the green tree whose captures were compared) (evidence: build/route.go) (assumption: A round that opened both files and then edited also counts, so it writes the event for the tree it compared) (source: request)
- Ask only after a builder round: a pass after a drifted review or a moved base and the gate of a declared stage get no comparison round (decision: D10, round 1) (evidence: build/route.go; build/builder.go) (source: request)

## Proof size
The behavior is only visible inside a Build with a scripted external builder and reviewer, and those fakes are test helpers of the `build` package. No existing step reports tool events that depend on the feedback of the round. One Go witness, added through a go overlay, therefore runs a Build from a plan and reports what it saw. The step file compiles it once per run and compares the report with the feature.

## Source comparison
- Addressed: Need 1 and acceptance item 1, in scenario "A green candidate goes back with the picture and the capture", with the full text of the request.
- Addressed: Need 4 and 8 and acceptance item 2, in scenario "A comparison without an edit leads to Review on the same pass".
- Addressed: Need 5 and acceptance item 3, in scenario "An edit in the comparison round is verified and compared again".
- Addressed: Need 6 and acceptance item 4, in scenario "A picture that stays closed stops the Build".
- Addressed: Need 3 and acceptance item 5, in scenarios "Files opened in an earlier round do not count", "A failed, denied or unanswered Read does not count" and "Relative paths and symbolic links count as the file they lead to".
- Addressed: Need 2, every such entry and no entry without a kept capture, in scenario "Every pair with a kept capture must be opened in one round".
- Addressed: Need 7 and acceptance item 6, in scenario "At most three green trees are sent back".
- Addressed: the case to keep covered, in scenario "Only a builder that declares images gets a comparison round".
- Addressed: the unchanged pass after a drifted review, in scenario "A pass after a drifted review gets no comparison round".
- Addressed: the request asks for each case as a Go test in the build package; the Tests section lists them for the Build.
- Superseded: a green pass of an external builder that declares images no longer leads straight to Review when it kept a capture of a design-reference entry.

## Tests
- A green pass with a kept capture of an entry returns the round with the text and both paths, and no review has started: add a Go test in the build package with the scripted external builder (integration)
- A counted comparison without an edit lands with one verification pass, one review and one design_comparison event: add a Go test in the build package (integration)
- A comparison round that edits is verified and asked for again with another capture path: add a Go test in the build package (integration)
- A file left closed in two comparison rounds stops as candidate/design_comparison_missing without a review and keeps the edit: add a Go test in the build package (integration)
- Reads of an earlier round and failed, denied or unanswered Reads do not count, while relative paths and symbolic links do: add a table-driven Go test in the build package (integration)
- Every pair must be opened, and an entry without a kept capture is not asked for: add a Go test in the build package (integration)
- The fourth green tree goes to Review with one design_comparison_limit event for an executor without a round limit: add a Go test in the build package (integration)
- An executor without images for the build role gets no comparison round: add a Go test in the build package (integration)
- Only top-level closed kogen-design-reference blocks with a JSON array declare entries: add a table-driven Go test of the block reader (unit)
- Build relies on the name and path of Captures.Kept: extend the suite in consumes/kogen-verification (integration)
- A pass after a drifted review gets no comparison round: the scenario of that name in acceptance.feature (scenario)
- Checkpoints of Builds without a comparison keep their bytes: the state goldens in build/state_golden_test.go (existing)

## Feasibility
- none
