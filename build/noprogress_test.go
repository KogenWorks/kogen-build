package build

import (
	"os"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

// A builder round that leaves the candidate unchanged after a red pass is not verified again:
// the first gets a notice and the second stops the Build.

// says is a response of text only: the builder ends its turn without a tool call.
func says(text string) handler {
	return sse(map[string]any{"type": "message", "id": "msg-say", "role": "assistant",
		"content": []any{map[string]any{"type": "output_text", "text": text}}})
}

// sayings are enough text-only answers to show an unbounded loop if the Build kept asking.
func sayings(n int) []handler {
	var h []handler
	for i := 0; i < n; i++ {
		h = append(h, says("Pass remains red; I made no correction and cannot finish."))
	}
	return h
}

const goalStopText = "candidate/no_progress: the goal remains unmet after repeated actions, messages or edits without progress; edits are left in place\n  unmet: "

func passEvents(t *testing.T, e *env, id string) int {
	t.Helper()
	log, err := os.ReadFile(e.runPath(id, "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(log), `"event":"pass"`)
}

func TestASecondRoundWithoutEditsIntoTheSameRedStopsWithTheCandidatePreserved(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	head := e.head()
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}))
	e.prov.then(sayings(12)...)
	a := e.build()
	if a.exit != 1 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	out := a.out.String()
	contains(t, "stdout", out, "failed fixture: no_progress (Build "+id+")\n")
	contains(t, "stdout", out, goalStopText+"failed: First (line 2); failed: Second (line 5)\n")
	contains(t, "stdout", out, "  edited: app.txt\n")
	eq(t, "model requests", e.prov.count(), 5)
	eq(t, "pass events", passEvents(t, e, id), 5)
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("no_progress"))
	eq(t, "passes", res["passes"], any(float64(5)))
	eq(t, "candidate", e.read("app.txt"), "red\n")
	eq(t, "head", e.head(), head)
}

// lastInput is the text the builder received last in a request: a user message or the output
// that answers its finish call.
func lastInput(req map[string]any) string {
	items, _ := req["input"].([]any)
	if len(items) == 0 {
		return ""
	}
	it, _ := items[len(items)-1].(map[string]any)
	if s, ok := it["output"].(string); ok {
		return s
	}
	switch c := it["content"].(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, p := range c {
			if m, ok := p.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

const noEditNoticeText = "Round 2 made no edits: the candidate is byte-identical to the tree verification pass 1 checked, so it was not verified again; pass 1 is still red.\n" +
	"Make an edit toward the first named failure: failed: First (line 2).\n" +
	"If a correct implementation cannot make it pass because a protected file is wrong, report a protected-file blocker with its paths, the contradiction and your observed evidence instead.\n" +
	"Another round without edits stops the Build as no_progress (no edits)."

func TestARoundWithoutEditsIntoTheSameRedIsNotVerifiedAgainAndGetsOnlyTheNotice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	f.then(
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		says("The round is complete."),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}),
	)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	id := e.onlyRun()
	reqs := f.requests()
	eq(t, "model requests", len(reqs), 3)
	eq(t, "outcome", e.result(id)["outcome"], any("landed"))
	eq(t, "passes", e.result(id)["passes"], any(float64(3)))
	eq(t, "pass events", passEvents(t, e, id), 3)
	const unmet = "Goal not reached. Unmet items:\n- failed: First (line 2)\n- failed: Second (line 5)"
	eq(t, "the builder's message after the first turn", lastInput(reqs[1]), unmet)
	eq(t, "the builder's message after the text-only turn", lastInput(reqs[2]), unmet+"\nUse a tool to investigate or repair the failure.")
}

func TestAReadOnlyRoundCountsAsARoundWithoutEdits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	f.then(
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		f.calls("read_file", map[string]any{"path": "app.txt"}),
		says("I changed nothing."),
	)
	f.then(sayings(12)...)
	a := e.build()
	eq(t, "exit", a.exit, 1)
	id := e.onlyRun()
	contains(t, "stdout", a.out.String(), goalStopText+"failed: First (line 2); failed: Second (line 5)\n")
	eq(t, "model requests", f.count(), 6)
	eq(t, "pass events", passEvents(t, e, id), 6)
}

func TestARoundThatEditsIsVerifiedEvenWhenTheFailingSetIsUnchanged(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	f.then(
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\nagain\n"}),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}),
	)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "passes", e.result(e.onlyRun())["passes"], any(float64(3)))
	eq(t, "model requests", f.count(), 3)
}

// Rewrites still run verification, but edits that never reduce the unmet items stop the Build.
func TestRepeatedFailureDespiteRewritesStops(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	for i := 0; i < 8; i++ {
		f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n" + strings.Repeat("x\n", i)}))
	}
	a := e.build()
	eq(t, "exit", a.exit, 1)
	id := e.onlyRun()
	eq(t, "passes", passEvents(t, e, id), 5)
	eq(t, "model requests", f.count(), 5)
	contains(t, "diagnostic", a.out.String(), goalStopText)
	contains(t, "scenario", a.out.String(), "failed: First (line 2)")
	events := eventsNamed(e.events(id), "goal_result")
	if len(events) != 1 {
		t.Fatalf("events: %v", events)
	}
	eq(t, "outcome", events[0]["outcome"], any("unchanged"))
	eq(t, "turns", events[0]["turns"], any(float64(5)))
	eq(t, "conversations", events[0]["conversations"], any(float64(2)))
}

// A rewrite round is not a round without edits and gives the remembered red pass: the text-only
// rounds after it are measured against pass 2.
func TestARewriteRoundIsNotCountedAsWithoutEditsAndGivesTheRememberedRedPass(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	f.then(
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		says("I changed nothing."),
		says("Still nothing."),
	)
	f.then(sayings(5)...)
	a := e.build()
	eq(t, "exit", a.exit, 1)
	id := e.onlyRun()
	out := a.out.String()
	contains(t, "stdout", out, goalStopText+"failed: First (line 2); failed: Second (line 5)\n")
	eq(t, "model requests", f.count(), 6)
	eq(t, "pass events", passEvents(t, e, id), 6)
}

func TestAChangedFileModeIsProgressForARoundWithoutAToolCall(t *testing.T) {
	t.Parallel()
	// The fixer flips the executable bit each round: same content, different candidate tree.
	e := newEnv(t, func(c *project.Config) {
		c.Fix = []string{"if test -x run.sh; then chmod -x run.sh; else chmod +x run.sh; fi"}
	})
	f := e.prov
	f.then(
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"},
			"write_file", map[string]any{"path": "run.sh", "content": "#!/bin/sh\n"}),
		says("Nothing to add yet."),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}),
	)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "model requests", f.count(), 3)
}

func TestAnIgnoredFileChangeIsNotProgressBecauseVerificationSeesOnlyTheCandidateTree(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "tick", Run: "printf x >> .kogen/local/ignored-tick"}}
	})
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}))
	e.prov.then(sayings(5)...)
	a := e.build()
	eq(t, "exit", a.exit, 1)
	contains(t, "stdout", a.out.String(), goalStopText)
	eq(t, "model requests", e.prov.count(), 5)
	eq(t, "pass events", passEvents(t, e, e.onlyRun()), 5)
}

func TestARedStageGateRepeatedWithoutEditsStopsAtTheStage(t *testing.T) {
	t.Parallel()
	checks := []string{"if grep -qx red app.txt; then echo scoped-red; exit 23; fi"}
	e, _ := stagedEnv(t, checks)
	f := e.prov
	f.then(f.calls(stageWrite(f, "red")...))
	f.then(sayings(12)...)
	a := e.build()
	eq(t, "exit", a.exit, 1)
	out := a.out.String()
	contains(t, "stdout", out, "candidate/no_progress: four consecutive verification passes have identical failures; edits are left in place")
	contains(t, "stdout", out, "stage-foundation-1")
	eq(t, "model requests", f.count(), 4)
	eq(t, "candidate", e.read("app.txt"), "red\n")
	_, _, state := e.stageCheckpoint()
	eq(t, "active", state["stage_progress"].(map[string]any)["active"], any("foundation"))
}

func TestAStoppedNoProgressBuildResumesFromItsCheckpoint(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}))
	f.then(sayings(4)...)
	a := e.build()
	eq(t, "exit", a.exit, 1)
	id := e.onlyRun()
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}))
	r := e.resume(id)
	if r.exit != 0 {
		t.Fatalf("resume exit %d\n%s", r.exit, r.shown())
	}
	eq(t, "candidate", e.read("app.txt"), "green\n")
}

func TestRepeatedFailureStreakResets(t *testing.T) {
	t.Parallel()
	base := verify.Pass{Clean: true, Failing: []string{"check"}, Checks: []verify.CommandResult{{Name: "check", Status: 1, Output: "first"}}}
	for _, tc := range []struct {
		name   string
		stage  string
		change func(*verify.Pass)
		want   int
	}{
		{"green", "s", func(p *verify.Pass) { p.Green = true }, 0},
		{"unclean", "s", func(p *verify.Pass) { p.Clean = false }, 0},
		{"moved", "s", func(p *verify.Pass) { p.Moved = []string{"x"} }, 0},
		{"stage", "other", func(p *verify.Pass) {}, 1},
		{"feedback", "s", func(p *verify.Pass) { p.Checks = []verify.CommandResult{{Name: "check", Status: 1, Output: "changed"}} }, 1},
		{"failing", "s", func(p *verify.Pass) { p.Failing = []string{"other"} }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &Attempt{State: State{Config: &project.Config{}}}
			for i := 0; i < 3; i++ {
				p := base
				p.N = i + 1
				p.Tree = itoa(i)
				if err := b.repeatedFailure("s", p); err != nil {
					t.Fatal(err)
				}
			}
			p := base
			tc.change(&p)
			if err := b.repeatedFailure(tc.stage, p); err != nil {
				t.Fatal(err)
			}
			eq(t, "count", b.noEdit.redCount, tc.want)
			if tc.want == 0 {
				if err := b.repeatedFailure("s", base); err != nil {
					t.Fatal(err)
				}
				eq(t, "restart", b.noEdit.redCount, 1)
			}
		})
	}
}

func TestRepeatedStageFailureDespiteEditsStops(t *testing.T) {
	t.Parallel()
	e, _ := stagedEnv(t, []string{"echo scoped-red; exit 23"})
	f := e.prov
	for i := 0; i < 5; i++ {
		f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n" + strings.Repeat("x\n", i)}))
	}
	a := e.build()
	eq(t, "exit", a.exit, 1)
	contains(t, "diagnostic", a.out.String(), "candidate/no_progress")
	contains(t, "failing", a.out.String(), "stage-foundation-1")
	events := eventsNamed(e.events(e.onlyRun()), "no_progress")
	if len(events) != 1 {
		t.Fatalf("events: %v", events)
	}
	eq(t, "count", events[0]["count"], any(float64(4)))
}

func TestNoEditRoundVerifiesAgainOnlyAfterAHostFailedRedPass(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		checks []verify.CommandResult
		again  bool
	}{
		{"timeout", []verify.CommandResult{{Name: "test", Status: 1, Output: "panic: test timed out after 1m0s\n"}}, true},
		{"memory", []verify.CommandResult{{Name: "test", Status: 1, Output: "fatal: cannot allocate memory\n"}}, true},
		{"files", []verify.CommandResult{{Name: "test", Status: 1, Output: "open x: too many open files\n"}}, true},
		{"ordinary and disk", []verify.CommandResult{
			{Name: "vet", Status: 1, Output: "--- FAIL: TestV\nFAIL\n"},
			{Name: "test", Status: 1, Output: "write /tmp/a: no space left on device\n"},
		}, true},
		{"ordinary only", []verify.CommandResult{{Name: "test", Status: 1, Output: "--- FAIL: TestX\nFAIL\n"}}, false},
		{"passing check with the line", []verify.CommandResult{{Name: "test", Status: 0, Output: "no space left on device\n"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eq(t, "host failed", hostFailedPass(verify.Pass{Checks: tc.checks}), tc.again)
		})
	}
}

// The notice quotes the first nonblank trimmed output line of the first failing check, cut to 200
// characters, and quotes nothing for an acceptance scenario or a check without output.
func TestNoEditNoticeQuotesTheFirstOutputLineOfTheFirstFailingCheck(t *testing.T) {
	t.Parallel()
	const head = "Make an edit toward the first named failure: test.\n"
	scenario := &verify.Acceptance{Scenarios: []verify.ScenarioResult{{Name: "Add overflows", Line: 12, Status: "failed"}}}
	for _, tc := range []struct {
		name string
		pass verify.Pass
		want string
	}{
		{"first nonblank line, trimmed", verify.Pass{N: 1, Failing: []string{"test"}, Checks: []verify.CommandResult{
			{Name: "lint", Status: 0, Output: "lint note\n"},
			{Name: "test", Status: 1, Output: "\n  \n  --- FAIL: TestX  \nlast line\n"},
		}}, head + "First line of its output: --- FAIL: TestX\n"},
		{"other failing check is not quoted", verify.Pass{N: 1, Failing: []string{"test", "vet"}, Checks: []verify.CommandResult{
			{Name: "vet", Status: 1, Output: "vet says\n"},
			{Name: "test", Status: 1, Output: "test says\n"},
		}}, head + "First line of its output: test says\n"},
		{"300 characters cut to 200", verify.Pass{N: 1, Failing: []string{"test"}, Checks: []verify.CommandResult{
			{Name: "test", Status: 1, Output: strings.Repeat("é", 300) + "\n"},
		}}, head + "First line of its output: " + strings.Repeat("é", 200) + "\n"},
		{"200 characters kept", verify.Pass{N: 1, Failing: []string{"test"}, Checks: []verify.CommandResult{
			{Name: "test", Status: 1, Output: strings.Repeat("x", 200)},
		}}, head + "First line of its output: " + strings.Repeat("x", 200) + "\n"},
		{"blank output", verify.Pass{N: 1, Failing: []string{"test"}, Checks: []verify.CommandResult{
			{Name: "test", Status: 1, Output: " \n\t\n"},
		}}, head},
		{"acceptance scenario first", verify.Pass{N: 1, Failing: []string{"acceptance", "test"}, Acceptance: scenario, Checks: []verify.CommandResult{
			{Name: "test", Status: 1, Output: "boom\n"},
		}}, "Make an edit toward the first named failure: failed: Add overflows (line 12).\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := noEditNotice(2, tc.pass)
			if !strings.Contains(got, tc.want+"If a correct implementation") {
				t.Fatalf("the notice does not contain %q right before the blocker sentence:\n%s", tc.want, got)
			}
		})
	}
}

// The stop gains the output line right after the first failure line; every other line is kept.
func TestNoEditStopQuotesTheFirstOutputLineAfterTheFirstFailureLine(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "test", Run: "if grep -q '^a-1' app.txt; then printf '\\n  --- FAIL: TestX \\nlast\\n'; exit 1; fi"}}
	})
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "a-1\n"}))
	e.prov.then(sayings(12)...)
	a := e.build()
	if a.exit != 1 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	contains(t, "stop lines", a.out.String(), goalStopText+"failed check test (")
	contains(t, "stop lines", a.out.String(), "--- FAIL: TestX")
}
