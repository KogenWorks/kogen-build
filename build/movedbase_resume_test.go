package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// advanceMainClean advances the destination branch to a new commit that adds upstream.txt,
// without rewriting the held candidate or its index, and returns the destination commit and the
// expected clean replay of the reviewed tree there (formed in a separate index). It is the local
// moved-destination fixture beside these tests, mirroring the acceptance witness.
func advanceMainClean(e *env, start, reviewed string) (dest, rebased string) {
	e.t.Helper()
	e.write("upstream.txt", "upstream\n")
	orig := e.git
	e.git = append(append([]string{}, orig...), "GIT_INDEX_FILE="+filepath.Join(e.t.TempDir(), "index"))
	withUpstream := func(base string) string {
		e.run("git", "read-tree", base)
		e.run("git", "add", "--", "upstream.txt")
		return e.gitOut("write-tree")
	}
	dest = e.gitOut("commit-tree", withUpstream(start), "-p", start, "-m", "Advance main independently")
	rebased = withUpstream(reviewed)
	e.git = orig
	if err := os.Remove(filepath.Join(e.root, "upstream.txt")); err != nil {
		e.t.Fatal(err)
	}
	e.run("git", "update-ref", "refs/heads/main", dest, start)
	if e.head() != dest || e.gitOut("rev-parse", "HEAD^") != start || rebased == reviewed {
		e.t.Fatal("fixture must advance main and yield a different tree when rebased")
	}
	return dest, rebased
}

// continuationRun is the one new run a resume links to the held Build.
func continuationRun(e *env, held string) string {
	e.t.Helper()
	child := ""
	for _, id := range e.runIDs() {
		if id != held {
			if child != "" {
				e.t.Fatalf("expected one continuation run, got %v", e.runIDs())
			}
			child = id
		}
	}
	if child == "" {
		e.t.Fatal("no continuation run")
	}
	return child
}

func TestMovedBaseResumeContinuesOnTheNewDestination(t *testing.T) {
	t.Parallel()
	// regression: a landing-held Build whose destination moved with a clean rebase continues.
	check := `printf '%s ' "$(cat app.txt)"; if test -f upstream.txt; then cat upstream.txt; else echo original; fi`
	e := newEnv(t, func(c *project.Config) { c.Checks = []project.Check{{Name: "tree-witness", Run: check}} })
	start := e.head()
	id, _ := e.commitFailedBuild()
	e.fixSigner()
	_, state := e.checkpoint(id)
	reviewed := state["continuation"].(map[string]any)["tree"].(string)
	dest, rebased := advanceMainClean(e, start, reviewed)

	r := e.resume(id)
	if r.exit != 0 || r.err != nil {
		t.Fatalf("exit %d err %v\n%s", r.exit, r.err, r.shown())
	}
	eq(t, "head parent", e.gitOut("rev-parse", "HEAD^"), dest)
	eq(t, "head tree", e.gitOut("rev-parse", "HEAD^{tree}"), strippedTree(t, e, rebased))
	child := continuationRun(e, id)
	res := e.result(child)
	eq(t, "outcome", res["outcome"], any("landed"))
	eq(t, "resumed_from", res["resumed_from"], any(id))

	events := e.events(child)
	plan := -1
	for i, ev := range events {
		if ev["event"] == "check_plan" && ev["base"] == dest && ev["tree"] == rebased {
			plan = i
		}
	}
	if plan < 0 {
		t.Fatalf("no check_plan for destination %s and rebased tree %s", dest, rebased)
	}
	green := false
	for _, ev := range events[plan+1:] {
		if ev["event"] == "pass" && ev["pass"] == events[plan]["pass"] {
			green = ev["green"] == true
		}
	}
	if !green {
		t.Fatal("no green pass of the rebased tree")
	}
	found := false
	for _, ev := range eventsNamed(events, "command_result") {
		if ev["name"] == "tree-witness" {
			found = true
			eq(t, "fresh check output", ev["output"], any("candidate upstream\n"))
			eq(t, "fresh check status", ev["status"], any(float64(0)))
		}
	}
	if !found {
		t.Fatal("fresh configured check did not run")
	}
}

func TestMovedBaseResumeRedRerunStaysUnlanded(t *testing.T) {
	t.Parallel()
	// integration: red verification on the rebased tree cannot land or return stale green checks.
	check := `if test -f upstream.txt; then echo red-on-rebased >&2; exit 1; fi; echo ok`
	e := newEnv(t, func(c *project.Config) { c.Checks = []project.Check{{Name: "tree-witness", Run: check}} })
	start := e.head()
	id, _ := e.commitFailedBuild()
	e.fixSigner()
	_, state := e.checkpoint(id)
	reviewed := state["continuation"].(map[string]any)["tree"].(string)
	dest, rebased := advanceMainClean(e, start, reviewed)

	var outcome Outcome
	r := e.resume(id, func(in *ResumeInput) { in.Outcome = &outcome })
	if len(outcome.Checks) != 1 || outcome.Checks[0].Name != "tree-witness" || outcome.Checks[0].Status == 0 || outcome.Checks[0].Output != "red-on-rebased\n" || outcome.Tree != rebased {
		t.Fatalf("red continuation returned stale or missing evidence: %+v", outcome)
	}
	eq(t, "exit", r.exit, 1)
	contains(t, "stop", r.shown(), "moved_base_red")
	eq(t, "head", e.head(), dest)
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
	child := continuationRun(e, id)
	res := e.result(child)
	if res["outcome"] == "landed" {
		t.Fatal("a red rebased rerun landed")
	}
	eq(t, "resumed_from", res["resumed_from"], any(id))

	events := e.events(child)
	plan := -1
	for i, ev := range events {
		if ev["event"] == "check_plan" && ev["base"] == dest && ev["tree"] == rebased {
			plan = i
		}
	}
	if plan < 0 {
		t.Fatalf("no check_plan for destination %s and rebased tree %s", dest, rebased)
	}
	red := false
	for _, ev := range eventsNamed(events, "command_result") {
		if ev["name"] == "tree-witness" {
			if ev["status"] != float64(0) {
				red = true
			}
		}
	}
	if !red {
		t.Fatal("the rebased rerun returned a stale green check instead of its new red result")
	}
	for _, ev := range events[plan+1:] {
		if ev["event"] == "pass" && ev["pass"] == events[plan]["pass"] && ev["green"] == true {
			t.Fatal("the rebased rerun recorded a green pass")
		}
	}
}

func TestMovedBaseRefusesProtectedDriftAndIgnoredCollision(t *testing.T) {
	for _, tc := range []struct {
		name, path, content string
		ignored             bool
	}{
		{"protected", ".kogen/project.yaml", "changed upstream\n", false},
		{"ignored collision", "upstream.txt", "keep my ignored file\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			start := e.head()
			id, requests := e.commitFailedBuild()
			e.fixSigner()
			if tc.ignored {
				_, state := e.checkpoint(id)
				reviewed := state["continuation"].(map[string]any)["tree"].(string)
				advanceMainClean(e, start, reviewed)
				f, err := os.OpenFile(filepath.Join(e.root, ".git", "info", "exclude"), os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.WriteString("\nupstream.txt\n"); err != nil {
					t.Fatal(err)
				}
				f.Close()
				e.write(tc.path, tc.content)
			} else {
				original := e.read(tc.path)
				e.write(tc.path, tc.content)
				orig := e.git
				e.git = append(append([]string{}, orig...), "GIT_INDEX_FILE="+filepath.Join(t.TempDir(), "index"))
				e.run("git", "read-tree", start)
				e.run("git", "add", "--", tc.path)
				tree := e.gitOut("write-tree")
				dest := e.gitOut("commit-tree", tree, "-p", start, "-m", "upstream")
				e.git = orig
				e.write(tc.path, original)
				e.run("git", "update-ref", "refs/heads/main", dest, start)
			}
			head := e.head()
			r := e.resume(id)
			eq(t, "refused", r.exit, 1)
			eq(t, "head unchanged", e.head(), head)
			eq(t, "no new run", e.onlyRun(), id)
			eq(t, "no provider requests", e.prov.count(), requests)
			if tc.ignored {
				eq(t, "ignored file preserved", e.read(tc.path), tc.content)
			}
		})
	}
}

func TestMovedBaseRefusesNewProtectedGlobMatch(t *testing.T) {
	e := newEnv(t, func(c *project.Config) { c.Protect = []string{"**/*.guard"} })
	start := e.head()
	id, requests := e.commitFailedBuild()
	e.fixSigner()
	e.write("new.guard", "upstream protected\n")
	orig := e.git
	e.git = append(append([]string{}, orig...), "GIT_INDEX_FILE="+filepath.Join(t.TempDir(), "index"))
	e.run("git", "read-tree", start)
	e.run("git", "add", "new.guard")
	tree := e.gitOut("write-tree")
	dest := e.gitOut("commit-tree", tree, "-p", start, "-m", "upstream")
	e.git = orig
	if err := os.Remove(filepath.Join(e.root, "new.guard")); err != nil {
		t.Fatal(err)
	}
	e.run("git", "update-ref", "refs/heads/main", dest, start)
	r := e.resume(id)
	eq(t, "refused", r.exit, 1)
	eq(t, "destination", e.head(), dest)
	eq(t, "no new run", e.onlyRun(), id)
	eq(t, "no provider requests", e.prov.count(), requests)
	if _, err := os.Lstat(filepath.Join(e.root, "new.guard")); !os.IsNotExist(err) {
		t.Fatalf("protected file materialized: %v", err)
	}
}

func TestMovedBaseUsesCheckedOutBranch(t *testing.T) {
	e := newEnv(t, func(c *project.Config) { c.Checks = nil })
	start := e.head()
	id, _ := e.commitFailedBuild()
	e.fixSigner()
	_, state := e.checkpoint(id)
	reviewed := state["continuation"].(map[string]any)["tree"].(string)
	dest, rebased := advanceMainClean(e, start, reviewed)
	e.run("git", "branch", "-m", "topic")
	var outcome Outcome
	r := e.resume(id, func(in *ResumeInput) { in.Outcome = &outcome })
	if r.exit != 0 {
		t.Fatalf("resume: %s", r.shown())
	}
	eq(t, "branch", e.run("git", "branch", "--show-current"), "topic\n")
	eq(t, "parent", e.gitOut("rev-parse", "HEAD^"), dest)
	eq(t, "tree", e.gitOut("rev-parse", "HEAD^{tree}"), strippedTree(t, e, rebased))
	if len(outcome.Checks) != 0 {
		t.Fatalf("expected no configured checks: %+v", outcome.Checks)
	}
}
