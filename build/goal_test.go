package build

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestGoalRequiresEveryCheckGreen(t *testing.T) {
	t.Parallel()
	green := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "go-test"}}}
	if got := goalFailures(green); got != nil {
		t.Fatalf("green pass: %v", got)
	}
	for name, pass := range map[string]verify.Pass{
		"not green":     {Clean: true},
		"check failed":  {Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "go-test", Status: 1}}},
		"check not run": {Clean: true, Green: true, NotRun: []string{"vet"}},
		"tree moved":    {Clean: true, Green: true, Moved: []string{"a"}},
		"unclean":       {Green: true},
	} {
		if got := goalFailures(pass); len(got) == 0 {
			t.Errorf("%s: no unmet items", name)
		}
	}
	got := goalFailures(verify.Pass{Clean: true, NotRun: []string{"vet"}, Checks: []verify.CommandResult{{Name: "go-test", Command: "go test", Status: 1}}})
	if len(got) != 2 || !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "check not run: vet") }) {
		t.Fatalf("all unmet results go back together: %v", got)
	}
}

func TestGoalNamesMovedFiles(t *testing.T) {
	t.Parallel()
	got := goalFailures(verify.Pass{Clean: true, Green: true, Moved: []string{"calc.py", "util.py"}})
	if len(got) != 1 || !strings.Contains(got[0], "files changed while checks ran: calc.py, util.py") {
		t.Fatalf("moved files are named: %v", got)
	}
}

func newGoalEnv(t *testing.T) *env {
	return newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "gate", Run: "grep -q candidate app.txt"}}
	})
}

func requestsText(e *env) []string {
	var out []string
	for _, r := range e.prov.requests() {
		b, _ := json.Marshal(r["input"])
		out = append(out, string(b))
	}
	return out
}

func TestGoalTextOnlyTurnGetsTheUnmetListBack(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	e.prov.then(says("I am thinking."))
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d %s", a.exit, a.shown())
	}
	reqs := requestsText(e)
	if len(reqs) < 2 || !strings.Contains(reqs[1], "Goal not reached. Unmet items:") || !strings.Contains(reqs[1], "failed check gate") {
		t.Fatalf("second request lacks the unmet list (%d requests)", len(reqs))
	}
}

func TestGoalRecoversOnceFreshThenStopsWithoutSuccess(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	e.prov.then(sayings(30)...)
	a := e.build()
	if a.exit != 1 {
		t.Fatalf("exit %d %s", a.exit, a.shown())
	}
	id := e.onlyRun()
	eq(t, "outcome", e.result(id)["outcome"], any("no_progress"))
	fresh := 0
	for _, r := range requestsText(e) {
		if strings.Contains(r, "Diff so far:") && !strings.Contains(r, "Pass remains red") {
			fresh++
		}
	}
	eq(t, "fresh conversations", fresh, 1)
	if n := e.prov.count(); n > 8 {
		t.Fatalf("%d requests, want a bounded number", n)
	}
	ev := eventsNamed(e.events(id), "goal_result")
	if len(ev) != 1 || ev[0]["conversations"] != float64(2) || ev[0]["outcome"] != "unchanged" {
		t.Fatalf("goal_result %v", ev)
	}
}

func TestGoalUsageIsSummedAcrossConversations(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	e.prov.then(sayings(3)...)
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d %s", a.exit, a.shown())
	}
	ev := eventsNamed(e.events(e.onlyRun()), "goal_result")
	if len(ev) != 1 || ev[0]["conversations"] != float64(2) {
		t.Fatalf("goal_result %v", ev)
	}
	usage := e.result(e.onlyRun())["usage"].(map[string]any)
	if usage["input"] != float64(e.prov.count()) {
		t.Fatalf("usage input %v over %d requests", usage["input"], e.prov.count())
	}
}

func TestGoalGreenRunRecordsExactlyOneVerificationPass(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d %s", a.exit, a.shown())
	}
	id := e.onlyRun()
	eq(t, "passes", e.result(id)["passes"], any(float64(1)))
	eq(t, "pass events", len(eventsNamed(e.events(id), "pass")), 1)
}

func TestGoalReusesThePassOfAnUnchangedTree(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	e.prov.then(says("one."), says("two."))
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d %s", a.exit, a.shown())
	}
	id := e.onlyRun()
	eq(t, "goal checks", len(eventsNamed(e.events(id), "goal_pass")), 3)
	eq(t, "passes", e.result(id)["passes"], any(float64(2)))
}

func TestGoalItemsCarryFailureDetail(t *testing.T) {
	t.Parallel()
	pass := verify.Pass{
		Clean:      true,
		Acceptance: &verify.Acceptance{Status: 1, Problems: []string{"failed: Odd numbers (line 8): AssertionError: expected 3", "exit 1 with all scenarios passed"}},
		Checks:     []verify.CommandResult{{Name: "go-test", Command: "go test", Status: 1, Output: "--- FAIL\nAssertionError: expected 3\n"}},
	}
	got := strings.Join(goalFailures(pass), "\n")
	for _, want := range []string{"AssertionError: expected 3", "exit 1 with all scenarios passed", "failed check go-test"} {
		if !strings.Contains(got, want) {
			t.Errorf("unmet list lacks %q: %s", want, got)
		}
	}
}

func TestGoalCountsARepairForARedPass(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	e.prov.then(says("one."))
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d %s", a.exit, a.shown())
	}
	eq(t, "repairs", e.result(e.onlyRun())["repairs"], any(float64(1)))
}
