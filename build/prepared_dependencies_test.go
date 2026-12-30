package build

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
)

func dependencyEvent(t *testing.T, e *env, id string) (map[string]any, bool) {
	t.Helper()
	for _, ev := range e.events(id) {
		if ev["event"] == "dependencies" {
			return ev, true
		}
	}
	return nil, false
}

func setupPreparedRepo(t *testing.T, cacheDir string, setup []string, checks []project.Check) *env {
	t.Helper()
	e := newEnv(t, func(c *project.Config) {
		c.Setup = setup
		c.Checks = checks
	})
	e.extraEnv = append(e.extraEnv, "KOGEN_PREPARED_BUILDS_DIR="+cacheDir)
	e.write(".gitignore", ".kogen/local/\ndeps/\n")
	e.write("go.mod", "module example.com/fixture\n\ngo 1.24.0\n")
	e.write("go.sum", "")
	e.run("git", "add", ".gitignore", "go.mod", "go.sum", ".kogen/project.yaml")
	e.run("git", "commit", "-qm", "lockfile and config")
	e.approve()
	return e
}

func TestBuildReusesPreparedDependencies(t *testing.T) {
	t.Parallel()
	cacheDir := physical(t, t.TempDir())
	trace := filepath.Join(physical(t, t.TempDir()), "setup.log")
	setup := []string{"sh -c 'echo run >> " + trace + " && mkdir -p deps/dep && echo ready > deps/dep/file.txt'"}
	checks := []project.Check{{Name: "dep", Run: "test -f deps/dep/file.txt"}}
	lineRe := func(status string) *regexp.Regexp {
		return regexp.MustCompile(`(?m)^kogen: dependencies ` + status + ` [0-9]+\.[0-9]{2}s$`)
	}

	e := setupPreparedRepo(t, cacheDir, setup, checks)
	e.useLineup("")
	f1 := newLineupExec(t)
	f1.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		return executor.RoundResult{Structured: verdictJSON("changes", blockingFinding)}, nil
	}
	a1 := e.build(withLineup(f1))
	wantStop(t, a1, "candidate/review_blocked")
	if !lineRe("prepared").MatchString(a1.errs.String()) {
		t.Fatalf("first build stderr missing prepared line:\n%s", a1.errs.String())
	}
	id1 := e.onlyRun()
	ev1, ok := dependencyEvent(t, e, id1)
	if !ok {
		t.Fatalf("first build missing dependencies event in log.jsonl")
	}
	if ev1["status"] != "prepared" || ev1["reused"] != false {
		t.Fatalf("first build dependencies event = %v, want status=prepared reused=false", ev1)
	}
	if _, hasElapsed := ev1["elapsed_ms"].(float64); !hasElapsed {
		t.Fatalf("first build dependencies event missing elapsed_ms: %v", ev1)
	}

	if !strings.Contains(a1.errs.String(), "kogen: running setup-1") {
		t.Fatalf("first build stderr missing setup-1 run:\n%s", a1.errs.String())
	}
	rawBefore, err := os.ReadFile(trace)
	if err != nil {
		t.Fatalf("read setup trace before second build: %v", err)
	}
	runsBefore := len(strings.Split(strings.TrimSpace(string(rawBefore)), "\n"))

	e.run("git", "checkout", "-q", "--", "app.txt")
	f2 := newLineupExec(t)
	f2.build = func(n int, root string, in executor.Input) (executor.RoundResult, error) {
		return externalWritesApp("second\n", executor.Usage{})(n, context.Background(), root, in)
	}
	f2.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
	a2 := e.build(withLineup(f2))
	if a2.exit != 0 || a2.err != nil {
		t.Fatalf("second build failed: exit=%d err=%v\n%s\n%s", a2.exit, a2.err, a2.out, a2.errs)
	}
	if !lineRe("reused").MatchString(a2.errs.String()) {
		t.Fatalf("second build stderr missing reused line:\n%s", a2.errs.String())
	}
	var id2 string
	for _, id := range e.runIDs() {
		if id != id1 {
			id2 = id
		}
	}
	if id2 == "" {
		t.Fatalf("second build run id not found in %v", e.runIDs())
	}
	ev2, ok := dependencyEvent(t, e, id2)
	if !ok {
		t.Fatalf("second build missing dependencies event in log.jsonl")
	}
	if ev2["status"] != "reused" || ev2["reused"] != true {
		t.Fatalf("second build dependencies event = %v, want status=reused reused=true", ev2)
	}
	if _, hasElapsed := ev2["elapsed_ms"].(float64); !hasElapsed {
		t.Fatalf("second build dependencies event missing elapsed_ms: %v", ev2)
	}

	raw, err := os.ReadFile(trace)
	if err != nil {
		t.Fatalf("read setup trace: %v", err)
	}
	runsAfter := len(strings.Split(strings.TrimSpace(string(raw)), "\n"))
	if runsAfter-runsBefore != 1 {
		t.Fatalf("second build setup runs = %d (before=%d after=%d), want 1", runsAfter-runsBefore, runsBefore, runsAfter)
	}
	_, afterVerify, ok := strings.Cut(a2.errs.String(), "kogen: verifying (pass 1)")
	if !ok {
		t.Fatalf("second build stderr missing verifying (pass 1):\n%s", a2.errs.String())
	}
	if strings.Contains(afterVerify, "kogen: running setup-1") {
		t.Fatalf("second build ran setup-1 during verification instead of reusing prepared dependencies:\n%s", afterVerify)
	}
}

func TestBuildDoesNotCopyDirtyDependencyEdits(t *testing.T) {
	t.Parallel()
	cacheDir := physical(t, t.TempDir())
	setup := []string{"mkdir -p deps/dep && echo clean > deps/dep/file.txt"}
	checks := []project.Check{{
		Name: "needs-dep-edit",
		Run:  `sh -c 'if [ "$(cat app.txt)" = "needs-edit" ]; then test -f deps/dep/manual-edit.txt; else test -f deps/dep/file.txt; fi'`,
	}}

	e := setupPreparedRepo(t, cacheDir, setup, checks)
	e.write("deps/dep/manual-edit.txt", "dirty\n")
	e.useLineup("")
	f := newLineupExec(t)
	f.build = func(n int, root string, in executor.Input) (executor.RoundResult, error) {
		if n > 1 {
			return executor.RoundResult{}, executor.Fail(executor.ReasonProtocol, "stop")
		}
		return externalWritesApp("needs-edit\n", executor.Usage{})(n, context.Background(), root, in)
	}
	f.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
	a := e.build(withLineup(f))
	if a.exit == 0 {
		t.Fatalf("build succeeded even though candidate depended on dirty file in checkout deps/dep/manual-edit.txt\n%s\n%s", a.out, a.errs)
	}
	if !strings.Contains(a.errs.String(), "needs-dep-edit") {
		t.Fatalf("expected needs-dep-edit failure in stderr, got:\n%s", a.errs.String())
	}
	if !strings.Contains(a.errs.String(), "kogen: dependencies prepared ") {
		t.Fatalf("expected prepared dependencies line in stderr, got:\n%s", a.errs.String())
	}

	e2 := setupPreparedRepo(t, cacheDir, setup, checks)
	e2.write("deps/dep/manual-edit.txt", "dirty-again\n")
	e2.useLineup("")
	f2 := newLineupExec(t)
	f2.build = func(n int, root string, in executor.Input) (executor.RoundResult, error) {
		if n > 1 {
			return executor.RoundResult{}, executor.Fail(executor.ReasonProtocol, "stop")
		}
		return externalWritesApp("needs-edit\n", executor.Usage{})(n, context.Background(), root, in)
	}
	f2.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
	a2 := e2.build(withLineup(f2))
	if a2.exit == 0 {
		t.Fatalf("reused build succeeded even though candidate depended on dirty file in checkout deps/dep/manual-edit.txt\n%s\n%s", a2.out, a2.errs)
	}
	if !strings.Contains(a2.errs.String(), "kogen: dependencies reused ") {
		t.Fatalf("expected reused dependencies line in stderr, got:\n%s", a2.errs.String())
	}
}

func TestBuildWithoutLockfileSkipsPreparedDependencies(t *testing.T) {
	t.Parallel()
	cacheDir := physical(t, t.TempDir())
	trace := filepath.Join(physical(t, t.TempDir()), "setup.log")
	e := newEnv(t, func(c *project.Config) {
		c.Setup = []string{"sh -c 'echo run >> " + trace + " && mkdir -p build_out && echo ok > build_out/ready'"}
		c.Checks = []project.Check{{Name: "ready", Run: "test -f build_out/ready"}}
	})
	e.extraEnv = append(e.extraEnv, "KOGEN_PREPARED_BUILDS_DIR="+cacheDir)
	e.write(".gitignore", ".kogen/local/\nbuild_out/\n")
	e.run("git", "add", ".gitignore", ".kogen/project.yaml")
	e.run("git", "commit", "-qm", "no lockfile config")
	e.approve()
	e.useLineup("")

	f := newLineupExec(t)
	f.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
	a := e.build(withLineup(f))
	if a.exit != 0 || a.err != nil {
		t.Fatalf("build without lockfile failed: exit=%d err=%v\n%s\n%s", a.exit, a.err, a.out, a.errs)
	}
	if strings.Contains(a.errs.String(), "kogen: dependencies ") {
		t.Fatalf("build without lockfile should not report prepared dependencies:\n%s", a.errs.String())
	}
	if ev, ok := dependencyEvent(t, e, e.onlyRun()); ok {
		t.Fatalf("build without lockfile logged unexpected dependencies event: %v", ev)
	}
	raw, err := os.ReadFile(trace)
	if err != nil {
		t.Fatalf("read setup trace: %v", err)
	}
	if got := strings.TrimSpace(string(raw)); got == "" {
		t.Fatalf("expected setup to run for project without lockfile")
	}
	entries, err := os.ReadDir(filepath.Join(cacheDir, "entries"))
	if err == nil && len(entries) > 0 {
		t.Fatalf("expected no prepared cache entries for project without lockfile, got %v", entries)
	}
}
