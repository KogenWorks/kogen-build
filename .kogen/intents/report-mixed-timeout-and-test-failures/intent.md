# Report failed tests alongside timeouts

Slug: report-mixed-timeout-and-test-failures
Model: not applicable — only the diagnostic changes, not the stop state machine
Acceptance:
- .kogen/intents/report-mixed-timeout-and-test-failures/acceptance.feature
- features/steps/report-mixed-timeout-and-test-failures__steps.js
- features/steps/report-mixed-timeout-and-test-failures__driver/report_test.go.txt
- features/steps/report-mixed-timeout-and-test-failures__driver/check.cjs

Correct only the repeated timeout diagnostic in build/envfailure.go. Report what the check printed instead of assigning responsibility. Replace both the unsupported verdict and the instruction to fix the host or base for timeouts. Update obsolete timeout message expectations without losing coverage.

## Decisions
- With mixed timeout and failing test output, report both signals with the failed test identity and pass evidence. Show the full slash-qualified Go failure name in the stop detail, not just its parent or a reference to a log. Treat indented --- FAIL: lines as failures whether before or after the timeout. A running test or package FAIL alone is not a named test failure. (source: request)
- Do not exonerate the candidate or claim a cause for the timeout. Keep timeout-only reporting distinct: report the timeout without implying a separate test failure. Apply neutrality throughout the message and guidance. (source: request)
- Retain the check and command, timeout line, both verification pass numbers, evidence log and candidate tree, no further builder round, edits left in place, kogen intent resume with the actual Build ID and fresh Build alternative or existing resume refusal as applicable. (evidence: build/envfailure.go) (source: request)
- Keep all stop conditions, codes, retries, execution and verification behavior unchanged. Preserve environment/host_or_base_failure, exit 3, event evidence and non-timeout diagnostics. No live model calls. (evidence: build/envfailure.go; build/env_failure_park_test.go) (source: request)

## Source comparison
- Addressed: request incident Build 4e9de41c on linux-macbook, remove-opencode-go-provider, go test ./... passes 5 and 6, 10m provider timeout and TestSessionCacheIdentityIsTheSessionID/opencode-go at session_cache_identity_test.go:99 with loop/invalid_task are represented by Mixed output and its offline Go fixture. The 15 Dec 17:49 UTC EU isolation on 86033c38 versus the three-file patch explains why the old attribution conflicts with the evidence; it is not a command to rerun or a timeout diagnosis.
- Superseded: the timeout assertion “this failure is in the host or the base, not in the candidate” and corresponding advice in build/envfailure.go. Both scenarios and Decisions cover neutral reporting, evidence, preserved edits and guidance. Timeout alone excludes invented failures. Existing native tests retain actual execution and stop coverage. No requested behavior omitted.

## Tests
- Mixed timeout and failed subtest in the rendered Build stop: add an offline native regression beside TestRepeatedHostTimeoutStopsTheNativeBuildAfterTheSecondPass using scripted check output and checking the diagnostic rather than echoed command text (regression)
- Timeout-only neutral wording, guidance, preserved candidate and stop evidence: update TestRepeatedHostTimeoutStopsTheNativeBuildAfterTheSecondPass in build/env_failure_park_test.go retaining all useful assertions (integration)
- Unchanged consecutive-pass and stage behavior: TestHostTimeoutsThatAreNotConsecutiveDoNotStopTheBuild and TestRepeatedHostTimeoutInTwoGatesOfAStageStopsTheBuild (existing)

## Feasibility
- Go 1.27.2 and Node 24 available; pinned sys error definition located (probe 1: exit 0, 0.4 s).
- Verified CommandResult fields and observed the existing focused native timeout test pass (probe 2: exit 0, 37.4 s). Confirmed sys.Error Detail and Lines and Run shape (probe 3: exit 0, 0.3 s).
- With repository modules and configured Cucumber, steps use go test -overlay <temporary map> -count=1 -v -run '^TestTimeoutReportWitness$' ./build. The map adds the listed Go fixture to build. Attempt.hostOrBaseStop(verify.Pass) receives successive failed go-test CommandResults; observed REPORT records with null then JSON sys.Error (Class, Reason, Detail, Lines, Exit, ProviderFailure) for both cases and the old unsupported verdict. Observer controls accepted matching and rejected swapped diagnostic payloads (probe 4: exit 0, 35.7 s). Generated implementation controls (probe 5: exit 0, under 0.1 s).
- evidence: {"id":"diagnostics","kind":"observer","inputs":["features/steps/report-mixed-timeout-and-test-failures__driver/check.cjs"],"observers":["features/steps/report-mixed-timeout-and-test-failures__driver/check.cjs"],"checks":[{"name":"good","command":"node features/steps/report-mixed-timeout-and-test-failures__driver/check.cjs good","exit":0,"output":"[]\n"},{"name":"bad","command":"node features/steps/report-mixed-timeout-and-test-failures__driver/check.cjs bad","exit":1,"output":"[\"failed subtest\",\"timeout alone\"]\n"}]}
