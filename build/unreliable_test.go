package build

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestFailingCheckAlsoFailingOnBaseRefusesCommit(t *testing.T) {
	t.Parallel()
	stateFile := filepath.Join(t.TempDir(), "base-fail-count")
	checkCmd := fmt.Sprintf(`sh -c 'n=$(cat "$1" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$1"; echo BROKEN-ON-BOTH; exit 5' _ %q`, stateFile)
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "both-fail", Run: checkCmd},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "updated\n"}))
	f.then(sayings(5)...)
	start := e.head()
	a := e.reviewed()
	if a.exit != 1 {
		t.Fatalf("got exit=%d err=%v, want exit=1\n%s", a.exit, a.err, a.shown())
	}
	eq(t, "head", e.head(), start)
	id := e.onlyRun()
	res := e.result(id)
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
	if strings.Contains(strings.ToLower(a.out.String()), "excused") {
		t.Fatalf("got excused in stdout:\n%s", a.out.String())
	}
	if strings.Contains(strings.ToLower(a.out.String()), "unreliable") {
		t.Fatalf("got unreliable in stdout:\n%s", a.out.String())
	}
	still := stringSlice(t, res["still_failing"])
	if !slices.Contains(still, "both-fail") {
		t.Fatalf("got still_failing=%v, want both-fail", still)
	}
	contains(t, "stdout", a.out.String(), "both-fail")
	eq(t, "unreliable_check events", len(eventsNamed(e.events(id), "unreliable_check")), 0)
	eq(t, "unreliable_check_rerun events", len(eventsNamed(e.events(id), "unreliable_check_rerun")), 0)
}

func TestCheckFailingOnceDoesNotCommitWithoutBuilderRoundPassing(t *testing.T) {
	t.Parallel()
	stateFile := filepath.Join(t.TempDir(), "flaky-count")
	flakyCmd := fmt.Sprintf(`sh -c 'n=$(cat "$1" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$1"; if [ "$n" -eq 2 ]; then echo FLAKY-ONCE; exit 7; fi; echo FLAKY-OK' _ %q`, stateFile)
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "flaky", Run: flakyCmd},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "updated\n"}))
	f.then(sayings(5)...)
	start := e.head()
	a := e.reviewed()
	if a.exit != 1 {
		t.Fatalf("got exit=%d err=%v, want exit=1\n%s", a.exit, a.err, a.shown())
	}
	eq(t, "head", e.head(), start)
	id := e.onlyRun()
	res := e.result(id)
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
	still := stringSlice(t, res["still_failing"])
	if !slices.Contains(still, "flaky") {
		t.Fatalf("got still_failing=%v, want flaky", still)
	}
	if strings.Contains(strings.ToLower(a.out.String()), "excused") {
		t.Fatalf("got excused in stdout:\n%s", a.out.String())
	}
	if strings.Contains(strings.ToLower(a.out.String()), "unreliable") {
		t.Fatalf("got unreliable in stdout:\n%s", a.out.String())
	}
	eq(t, "unreliable_check events", len(eventsNamed(e.events(id), "unreliable_check")), 0)
	eq(t, "unreliable_check_rerun events", len(eventsNamed(e.events(id), "unreliable_check_rerun")), 0)
}

func TestCheckFailingOnceCommitsAfterBuilderRoundPasses(t *testing.T) {
	t.Parallel()
	stateFile := filepath.Join(t.TempDir(), "flaky-round-count")
	flakyCmd := fmt.Sprintf(`sh -c 'n=$(cat "$1" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$1"; if [ "$n" -eq 2 ]; then echo FLAKY-ONCE; exit 7; fi; echo FLAKY-OK' _ %q`, stateFile)
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "flaky", Run: flakyCmd},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "first\n"}))
	f.then(says("saw failure, updating"))
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "second\n"}))
	f.then(says("done"))
	f.then(submit(f, "approve"))
	start := e.head()
	a := e.reviewed()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("got exit=%d err=%v, want exit=0 err=nil\n%s", a.exit, a.err, a.shown())
	}
	if e.head() == start {
		t.Fatalf("got head unchanged at %s, want commit", start)
	}
	id := e.onlyRun()
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("landed"))
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
	eq(t, "unreliable_check events", len(eventsNamed(e.events(id), "unreliable_check")), 0)
	eq(t, "unreliable_check_rerun events", len(eventsNamed(e.events(id), "unreliable_check_rerun")), 0)
}

func TestResumeSavedBuildWithForgivenPassRerunsChecksAndRefusesCommit(t *testing.T) {
	t.Parallel()
	gateFile := filepath.Join(t.TempDir(), "gate")
	if err := os.WriteFile(gateFile, []byte("pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	guardCmd := fmt.Sprintf(`sh -c 'grep -qx pass "$1" || { echo GUARD-FAIL; exit 5; }' _ %q`, gateFile)
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "guard", Run: guardCmd},
		}
	})
	start := e.head()
	id, _ := e.commitFailedBuild()
	cpPath := e.runPath(id, "checkpoint.json")
	raw, err := os.ReadFile(cpPath)
	if err != nil {
		t.Fatal(err)
	}
	loaded, why := decodeCheckpoint(raw)
	if why != "" {
		t.Fatalf("got decodeCheckpoint why=%q, want empty", why)
	}
	passN := loaded.State.LastPass.N
	var cp map[string]any
	if err := json.Unmarshal(raw, &cp); err != nil {
		t.Fatal(err)
	}
	state := cp["state"].(map[string]any)
	state["unreliable_checks"] = []map[string]any{
		{
			"name":                   "guard",
			"command":                guardCmd,
			"pass":                   passN,
			"candidate_status":       5,
			"candidate_rerun_status": 5,
			"base_status":            5,
		},
	}
	delete(state, "check_results")
	updated, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cpPath, updated, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gateFile, []byte("fail\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.fixSigner()
	r := e.resume(id)
	if r.exit != 1 {
		t.Fatalf("got exit=%d err=%v, want exit=1\n%s", r.exit, r.err, r.shown())
	}
	eq(t, "head", e.head(), start)
	child := ""
	for _, c := range e.runIDs() {
		if c != id {
			child = c
		}
	}
	if child == "" {
		t.Fatal("got no child run")
	}
	res := e.result(child)
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
	still := stringSlice(t, res["still_failing"])
	if !slices.Contains(still, "guard") {
		t.Fatalf("got still_failing=%v, want guard", still)
	}
	contains(t, "stdout", r.out.String(), "guard")
	if strings.Contains(strings.ToLower(r.out.String()), "excused") {
		t.Fatalf("got excused in stdout:\n%s", r.out.String())
	}
}

func TestAllChecksPassingCommitsAsToday(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "always-pass", Run: `sh -c 'echo OK'`},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "ok\n"}))
	f.then(submit(f, "approve"))
	start := e.head()
	a := e.reviewed()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("got exit=%d err=%v, want exit=0 err=nil\n%s", a.exit, a.err, a.shown())
	}
	if e.head() == start {
		t.Fatalf("got head unchanged at %s, want commit", start)
	}
	id := e.onlyRun()
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("landed"))
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
}

func stringSlice(t *testing.T, v any) []string {
	t.Helper()
	raw, ok := v.([]any)
	if !ok {
		t.Fatalf("got %T (%v), want []any", v, v)
	}
	out := make([]string, len(raw))
	for i, item := range raw {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("got element %T (%v), want string", item, item)
		}
		out[i] = s
	}
	return out
}
