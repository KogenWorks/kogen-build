# Allow explicitly retired historical deletions

Slug: build-deletes-intents-named-retired
Model: not applicable — a per-tree comparison against immutable approval and start inputs adds no lifecycle state
Acceptance:
- .kogen/intents/build-deletes-intents-named-retired/acceptance.feature
- features/steps/build-deletes-intents-named-retired__steps.js
- features/steps/build-deletes-intents-named-retired__driver/observe.txt

After the large-file editing release is installed, replace the blanket historical deletion ban for expressly retired material only. This is a permission for future approved changes; retire no real Intent here. Do not implement Shape discovery, alter configured checks or weaken protection of the approved baseline.

## Decisions
- The approved Intent's own text must name what is retired, and only that is released. Everything else stays protected. (source: request)
- Build may delete exactly those named files, and Verification no longer runs the retired scenarios. Everything not named stays protected as today: a Build that edits or deletes any other file of another Intent still stops with history_changed. (source: request)
- Recognize explicit affirmative retirement sentences in approved intent.md prose, including the forms in the feature, repeatable for multiple targets. Use the approved text, never candidate revisions or surrounding requests. Mere mentions, negations, illustrative code and instructions to retire behavior alone confer nothing. Document the supported wording for request authors. (assumption: the feature's plain sentences are sufficient as a deterministic authoring convention without interpreting arbitrary natural language) (source: request)
- A slug names its tracked Intent subtree and owned steps and drivers under features/steps, including existing legacy ownership. Use complete owner identities, not overlapping prefixes. An exact repository-relative file names just that file; naming an Intent's acceptance scenarios releases just its acceptance.feature. A scenario named by owner and exact title can release its file only if no unretired scenario shares it. Never authorize an in-place edit or an unrelated deletion. (evidence: build/history.go) (source: request)
- If Verification (kogen-verification) must change so retired scenarios are not run, that change is part of this one coordinated change set. Retain every unnamed scenario, including in shared files. (source: request)
- Compare start and candidate at the existing early, verified and commit gates, including resumed work. For mixed changes reject all offending paths together before landing, even beside a permitted deletion. Keep additions, excluded preexisting work, current baseline protection, checks and review rules unchanged. (evidence: build/build.go; build/history.go; build/commit.go) (source: request)
- Correct the builder instructions for approved retirements across native and external briefs, distinguishing permitted deletion from editing and frozen baseline paths. Explain how to perform authorized deletion with available tools without contradicting the two builder prompts. Preserve ordinary historical warnings otherwise. (evidence: build/builder.go; build/prompts/builder.md) (source: request)
- Without permission refuse with exit 1, candidate/history_changed and no commit. Name the obstructing owner slugs and paths in the diagnostic and explain that naming them for retirement in the request and carrying that into the approved Intent permits deletion. Give the same guidance to builders reporting a historical conflict before attempting edits. (source: request)
- Show actual deletions in the landed commit and identify retired owner slugs and full paths in the human Build summary. Report what was retired, not merely permissions. (evidence: build/commit.go) (source: request)

## Source comparison
Addressed Need and Acceptance 1–3 in Decisions and both feature tables: supersede historicalFilesNotice's unconditional ban for retirement and narrow historyChanged/historyIntact, not the protected baseline or independent gates. The 15 Dec 2026 build_blocked incidents 30df25e5 on eu-lanes and 35877ffe and cefbb243 on eu2 are represented by local conflicting feature, step and driver removals, not live reruns. The expected simplify-kogen-coordinator, simplify-kogen-setup and simplify-kogen-context cases need the same rule, not repository-specific permissions. Addressed Acceptance 4: Shape listing in kogen-shaping is deliberately omitted for follow-up. Verification coordination remains included as needed per Decisions. The build/build.go editing prerequisite is retained as a scheduling dependency, not a runtime switch.

## Tests
- Explicit scope vs incidental text, individual vs shared scenarios, multiple targets and exact legacy and modern ownership: add table cases for historical change classification (unit)
- Previously blocked deletion, current acceptance still running and exact commit and summary: retirement landing scenario using Build in a real Git fixture (regression)
- Missing, negative and partial authority, forbidden edits and owner guidance: history_changed scenario and extend TestHistoryDeletionIsRefusedBeforeChecks for mixed paths (integration)
- Builder instructions distinguish retired scope from ordinary history: extend TestBriefStatesHistoricalFilesRule and check external task material and historical blocker guidance (integration)
- Recheck final reviewed tree on commit and resume and report only actual removals: extend commit-failure resume coverage (integration)
- Ordinary additions and unchanged summary: TestHistoryAdditionsPassTheEarlyCheck and TestBuildLandsOneCommitWithTheIntentTrailer (existing)
- none: Git supplies whole-tree differences and listings in bulk; classification and summary operate in memory without per-file store or service work

## Feasibility
- Go 1.27.2 and Git fixture landing via TestBuildLandsOneCommitWithTheIntentTrailer succeeded (probe: exit 0, 45.9 s). Pinned verify/run.go passes project.FeaturePath(slug) to the runner via KOGEN_ACCEPTANCE_FEATURES (probe: exit 0, 6.0 s). Our fixture checks this current-only selection directly, including when historical files remain. No need for a separate executor of historical scenarios.
- Node 24 steps use Go test -overlay with a temporary TestObservedRetirement in ./build calling e.build() through build.Build with the local scripted provider, fixture approval, acceptance command and approving review stub. JSON rows carry exit, out (rendered Build result), commits (count string) and changes (Git name-status text). Baseline returned candidate/history_changed with no owner guidance (probe: exit 0, 41.2 s); whole-slug scratch control landed one commit with four deletions, acceptance 2/2 and review approved (probe: exit 0, 47.1 s). No live provider judgment claimed.
- evidence: {"id":"retirement","kind":"observer","inputs":["features/steps/build-deletes-intents-named-retired__driver/observe.txt"],"observers":["features/steps/build-deletes-intents-named-retired__steps.js"],"checks":[{"name":"good","command":"node features/steps/build-deletes-intents-named-retired__steps.js good","exit":0,"output":""},{"name":"bad","command":"node features/steps/build-deletes-intents-named-retired__steps.js bad","exit":1,"output":"rejected\n"}]}
