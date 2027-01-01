package build

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// Every configured check executes once on the first baseline and is reused from its green
// receipt on the second, in configured order; the reused pass carries no command time.
func TestBaselinePerBaseEligibility(t *testing.T) {
	t.Parallel()
	commands := []string{":", " :", ": ", "true", "sh -c :", ":; :", "date >/dev/null", "test -e /dev/null"}
	checks := make([]project.Check, len(commands))
	for i, c := range commands {
		checks[i] = project.Check{Name: fmt.Sprintf("check-%d", i), Run: c}
	}
	e := newEnv(t, func(c *project.Config) { c.Checks = checks })
	session, _, _ := e.session()
	run, err := StartRun(e.root)
	if err != nil {
		t.Fatal(err)
	}
	a := &Attempt{State: State{Root: e.root, Start: e.head(), Config: &project.Config{Checks: checks}, Run: run}, s: session}
	for i := 0; i < 2; i++ {
		if err := a.recordBaseline(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(a.CheckBaseline) != len(checks) {
			t.Fatalf("pass %d recorded %d results, want %d", i, len(a.CheckBaseline), len(checks))
		}
		for _, result := range a.CheckBaseline {
			if result.Status != 0 || result.Output != "" {
				t.Fatalf("unexpected result: %+v", result)
			}
		}
	}
	evs := e.events(run.ID)
	// Each check executed exactly once (the first pass); the second pass reused every receipt.
	for i := range checks {
		if count := len(commandResults(evs, checks[i].Name)); count != 1 {
			t.Errorf("%q actual evaluations %d, want 1", commands[i], count)
		}
	}
	hits := eventsNamed(evs, "baseline_reuse_receipt")
	if len(hits) != len(checks) {
		t.Fatalf("baseline_reuse_receipt events: %v, want one per check", hits)
	}
	for i, h := range hits {
		if h["name"] != checks[i].Name {
			t.Fatalf("reuse order: %v", hits)
		}
	}
	// The first pass observed a miss for every check and the second a hit; both list every check in order.
	shadow := eventsNamed(evs, "reuse_shadow")
	if len(shadow) != 2*len(checks) {
		t.Fatalf("reuse_shadow events: got %v, want one per check and pass", shadow)
	}
	for i, ev := range shadow {
		if ev["would_reuse"] != (i >= len(checks)) || ev["agrees"] != true {
			t.Fatalf("reuse_shadow %d: got %v, want a miss in the first pass and a hit in the second", i, ev)
		}
	}
	bcs := eventsNamed(evs, "baseline_checks")
	if len(bcs) != 2 {
		t.Fatalf("%d baseline_checks events, want 2", len(bcs))
	}
	for _, bc := range bcs {
		timings, _ := bc["timings"].([]any)
		if len(timings) != len(checks) {
			t.Fatalf("timings %v, want one entry per check", bc["timings"])
		}
		for i, row := range timings {
			m, _ := row.(map[string]any)
			if m["name"] != checks[i].Name {
				t.Fatalf("timings order: %v", timings)
			}
		}
	}
}

// Baseline and comparison retain actual successful output as well as failures.
func TestBaselineComparisonPassingOutput(t *testing.T) {
	t.Parallel()
	got := stateOf(verify.CommandResult{Name: "check", Command: "printf hello", Status: 0, Output: "hello"})
	if got.State != checkPassed || got.Status == nil || *got.Status != 0 || got.Output != "hello" {
		t.Fatalf("comparison lost actual result: %+v", got)
	}
}

func TestBaselinePerBaseFailures(t *testing.T) {
	t.Parallel()
	checks := []project.Check{{Name: "closed", Run: ":"}, {Name: "failure", Run: `printf 'failure-marker\n'; exit 7`}}
	e := newEnv(t, func(c *project.Config) { c.Checks = checks })
	f := e.prov
	f.then(refused())
	first := e.reviewed()
	if first.exit == 0 {
		t.Fatal("provider refusal unexpectedly landed")
	}
	ids := e.runIDs()
	if len(ids) != 1 {
		t.Fatalf("runs: %v", ids)
	}
	firstID := ids[0]
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}, "finish", map[string]any{"summary": "candidate"}), refused())
	start := e.head()
	second := e.reviewed()
	if second.exit == 0 || e.head() != start {
		t.Fatalf("failed final check landed: %s", second.shown())
	}
	var secondID string
	for _, id := range e.runIDs() {
		if id != firstID {
			secondID = id
		}
	}
	if secondID == "" {
		t.Fatal("missing second run")
	}
	for _, id := range []string{firstID, secondID} {
		rows := checkRows(t, e.result(id))
		if len(rows) != 2 || rows[0]["name"] != "closed" || rows[1]["name"] != "failure" || rows[1]["command"] != checks[1].Run {
			t.Fatalf("baseline order/commands: %v", rows)
		}
		expectSide(t, rows[0], "before", "passed", 0, "")
		expectSide(t, rows[1], "before", "failed", 7, "failure-marker")
		if len(commandResults(e.events(id), "failure")) == 0 {
			t.Fatal("shell failure did not execute")
		}
	}
	events := e.events(secondID)
	// The green check is reused from its receipt; the failing check has no green receipt and runs.
	hits := eventsNamed(events, "baseline_reuse_receipt")
	if len(hits) != 1 || hits[0]["name"] != "closed" {
		t.Fatalf("unexpected reuse: %v", hits)
	}
	for _, ev := range events {
		if ev["event"] == "command" && ev["before_change"] == true && ev["name"] == "closed" {
			t.Fatalf("reused check executed at the baseline: %v", ev)
		}
	}
	bcs := eventsNamed(events, "baseline_checks")
	if len(bcs) != 1 {
		t.Fatalf("%d baseline_checks events", len(bcs))
	}
	timings, _ := bcs[0]["timings"].([]any)
	if len(timings) != 2 {
		t.Fatalf("timings %v, want both checks in order", bcs[0]["timings"])
	}
	closed, _ := timings[0].(map[string]any)
	failure, _ := timings[1].(map[string]any)
	if closed["name"] != "closed" || closed["wall_ms"] != float64(0) || closed["started_at"] != closed["ended_at"] {
		t.Fatalf("reused check carries command time: %v", closed)
	}
	if failure["name"] != "failure" {
		t.Fatalf("timings order: %v", timings)
	}
	if got := commandResults(events, "failure"); len(got) < 2 || got[0] != 7 || got[1] != 7 {
		t.Fatalf("final failure did not run fresh: %v", got)
	}
	if len(f.reviewRequests()) != 0 {
		t.Fatal("review ran after red final check")
	}
	green := newEnv(t, func(c *project.Config) { c.Checks = []project.Check{{Name: "closed", Run: ":"}} })
	green.prov.then(refused())
	if result := green.reviewed(); result.exit == 0 {
		t.Fatal("first build unexpectedly landed")
	}
	firstGreenID := green.onlyRun()
	green.prov.then(landScript(green.prov)...)
	green.prov.then(submit(green.prov, "approve"))
	if result := green.reviewed(); result.exit != 0 {
		t.Fatalf("green build: %s", result.shown())
	}
	var greenID string
	for _, id := range green.runIDs() {
		if id != firstGreenID {
			greenID = id
		}
	}
	evs := green.events(greenID)
	if len(eventsNamed(evs, "baseline_reuse_receipt")) != 1 || len(eventsNamed(evs, "pass")) == 0 || len(green.prov.reviewRequests()) != 1 {
		t.Fatalf("green gate or review missing: %v", evs)
	}
	rows := checkRows(t, green.result(greenID))
	expectSide(t, rows[0], "after", "passed", 0, "")
}

// Receipt custody: a receipt lives in the repository's own Git directory, never carries the
// session's private environment, and is not trusted when the store is partial or corrupt.
func TestBaselinePerBaseCustody(t *testing.T) {
	t.Parallel()
	if os.Getenv("BASELINE_CUSTODY_CHILD") == "1" {
		root, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		run, err := StartRun(root)
		if err != nil {
			t.Fatal(err)
		}
		checks := []project.Check{{Name: "closed", Run: ":"}}
		a := &Attempt{State: State{Root: root, Start: "HEAD", Config: &project.Config{Checks: checks}, Run: run}, s: sys.NewWith(os.Environ(), root)}
		if err := a.recordBaseline(context.Background()); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(run.LogPath)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("CHILD_EVENTS=%s\n", strings.ReplaceAll(string(raw), "\n", "|"))
		return
	}
	root := t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.invalid")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git(root, "init", "-q")
	if err := os.Mkdir(filepath.Join(root, ".kogen"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".kogen", "keep"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".kogen/local/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	git(root, "add", ".")
	git(root, "commit", "-qm", "base")
	// Remake the committed tree through git so its modes match a git checkout under the process umask.
	if err := os.RemoveAll(filepath.Join(root, ".kogen")); err != nil {
		t.Fatal(err)
	}
	git(root, "checkout", "--", ".")
	independent := t.TempDir()
	// Use Git transport so the destination owns its Git directory and objects.
	git(root, "clone", "-q", "--no-local", root, independent)
	child := func(dir string) string {
		t.Helper()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^TestBaselinePerBaseCustody$", "-test.v")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "BASELINE_CUSTODY_CHILD=1", "BASELINE_CUSTODY_SECRET=private-custody-secret-724")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("child: %v: %s", err, out)
		}
		return string(out)
	}
	first := child(root)
	if !strings.Contains(first, `"event":"command_result"`) || strings.Contains(first, `"event":"baseline_reuse_receipt"`) {
		t.Fatalf("first events %s", first)
	}
	second := child(root)
	if !strings.Contains(second, `"event":"baseline_reuse_receipt"`) || strings.Contains(second, `"event":"command_result"`) {
		t.Fatalf("second events %s", second)
	}
	receiptPath := filepath.Join(root, ".git", reuseReceiptFile)
	raw, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "private-custody-secret-724") {
		t.Fatal("persisted secret")
	}
	if !strings.Contains(string(raw), `"name":"closed"`) {
		t.Fatalf("receipt store lacks the check: %s", raw)
	}
	if out := child(independent); strings.Contains(out, `"event":"baseline_reuse_receipt"`) || !strings.Contains(out, `"event":"command_result"`) {
		t.Fatalf("independent repository reused: %s", out)
	}
	// A complete store is reused by every concurrent reader; none executes the check.
	const readers = 6
	results := make([]string, readers)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i] = child(root) }(i)
	}
	wg.Wait()
	for _, out := range results {
		if !strings.Contains(out, `"event":"baseline_reuse_receipt"`) || strings.Contains(out, `"event":"command_result"`) {
			t.Fatalf("complete receipt not reused concurrently: %s", out)
		}
	}
	// A partial or corrupt store is never trusted: every reader runs the check instead.
	for _, broken := range []string{`{"key":"abc`, `{`, `{"key":"k","name":"closed","status":0,"wall_ms":0,"source":"baseline"}`, `not json`} {
		if err := os.WriteFile(receiptPath, []byte(broken), 0600); err != nil {
			t.Fatal(err)
		}
		out := child(root)
		if strings.Contains(out, `"event":"baseline_reuse_receipt"`) || !strings.Contains(out, `"event":"command_result"`) {
			t.Fatalf("broken receipt reused: %s", out)
		}
	}
}
