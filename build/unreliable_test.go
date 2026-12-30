package build

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestUnreliableCheckPassesOnCandidateRerun(t *testing.T) {
	t.Parallel()
	stateFile := filepath.Join(t.TempDir(), "flaky-count")
	flakyCmd := fmt.Sprintf(`sh -c 'n=$(cat "$1" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$1"; if [ "$n" -eq 2 ]; then echo FLAKY-ONCE; exit 7; fi; echo FLAKY-OK' _ %q`, stateFile)
	afterMarker := filepath.Join(t.TempDir(), "after-ran")
	afterCmd := fmt.Sprintf(`sh -c 'echo ran > "$1"; echo AFTER-OK' _ %q`, afterMarker)
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "flaky", Run: flakyCmd},
			{Name: "after", Run: afterCmd},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "updated\n"}))
	f.then(submit(f, "approve"))
	var outcome Outcome
	a := e.reviewed(func(in *Input) { in.Outcome = &outcome })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("got exit=%d err=%v, want exit=0 err=nil\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("landed"))
	rawList, ok := res["unreliable_checks"].([]any)
	if !ok || len(rawList) != 1 {
		t.Fatalf("got unreliable_checks=%v, want 1 entry", res["unreliable_checks"])
	}
	entry := rawList[0].(map[string]any)
	eq(t, "name", entry["name"], any("flaky"))
	eq(t, "candidate_status", entry["candidate_status"], any(float64(7)))
	eq(t, "candidate_rerun_status", entry["candidate_rerun_status"], any(float64(0)))
	eq(t, "base_status", entry["base_status"], any(float64(0)))
	if len(outcome.UnreliableChecks) != 1 || outcome.UnreliableChecks[0].Name != "flaky" {
		t.Fatalf("got outcome.UnreliableChecks=%+v, want 1 flaky entry", outcome.UnreliableChecks)
	}
	evs := eventsNamed(e.events(id), "unreliable_check")
	eq(t, "unreliable_check events", len(evs), 1)
	if _, err := os.Stat(afterMarker); err != nil {
		t.Fatalf("got after check not run (%v), want after check executed", err)
	}
	contains(t, "stdout", a.out.String(), "unreliable check flaky")
	contains(t, "stdout", a.out.String(), "flaky: passed → failed (excused; candidate=7, candidate rerun=0, base=0)")
}

func TestUnreliableCheckAlsoFailsOnBase(t *testing.T) {
	t.Parallel()
	stateFile := filepath.Join(t.TempDir(), "base-flaky-count")
	flakyCmd := fmt.Sprintf(`sh -c 'n=$(cat "$1" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$1"; if [ "$n" -eq 1 ]; then echo BASELINE-LUCKY-PASS; exit 0; fi; echo ALWAYS-FAIL-AFTER; exit 5' _ %q`, stateFile)
	afterMarker := filepath.Join(t.TempDir(), "after-base-ran")
	afterCmd := fmt.Sprintf(`sh -c 'echo ran > "$1"; echo AFTER-OK' _ %q`, afterMarker)
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "flaky", Run: flakyCmd},
			{Name: "after", Run: afterCmd},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "updated\n"}))
	f.then(submit(f, "approve"))
	var outcome Outcome
	a := e.reviewed(func(in *Input) { in.Outcome = &outcome })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("got exit=%d err=%v, want exit=0 err=nil\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("landed"))
	rawList, ok := res["unreliable_checks"].([]any)
	if !ok || len(rawList) != 1 {
		t.Fatalf("got unreliable_checks=%v, want 1 entry", res["unreliable_checks"])
	}
	entry := rawList[0].(map[string]any)
	eq(t, "name", entry["name"], any("flaky"))
	eq(t, "candidate_status", entry["candidate_status"], any(float64(5)))
	eq(t, "candidate_rerun_status", entry["candidate_rerun_status"], any(float64(5)))
	eq(t, "base_status", entry["base_status"], any(float64(5)))
	if len(outcome.UnreliableChecks) != 1 || outcome.UnreliableChecks[0].BaseStatus != 5 {
		t.Fatalf("got outcome.UnreliableChecks=%+v, want BaseStatus=5", outcome.UnreliableChecks)
	}
	if _, err := os.Stat(afterMarker); err != nil {
		t.Fatalf("got after check not run (%v), want after check executed", err)
	}
	contains(t, "stdout", a.out.String(), "unreliable check flaky")
	contains(t, "stdout", a.out.String(), "flaky: passed → failed (excused; candidate=5, candidate rerun=5, base=5)")
}

func TestConsistentCandidateFailurePassingOnBaseStillRefuses(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "guard", Run: `grep -qx ok status.txt || { echo GUARD-BROKEN; exit 9; }`},
		}
	})
	e.committing(map[string]string{"status.txt": "ok\n"})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "status.txt", "content": "bad\n"}))
	f.then(sayings(5)...)
	start := e.head()
	var outcome Outcome
	a := e.reviewed(func(in *Input) { in.Outcome = &outcome })
	if a.exit != 1 {
		t.Fatalf("got exit=%d err=%v, want exit=1\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	res := e.result(id)
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
	eq(t, "outcome.UnreliableChecks", len(outcome.UnreliableChecks), 0)
	eq(t, "head", e.head(), start)
	eq(t, "unreliable_check events", len(eventsNamed(e.events(id), "unreliable_check")), 0)
	reruns := eventsNamed(e.events(id), "unreliable_check_rerun")
	if len(reruns) == 0 {
		t.Fatalf("got 0 unreliable_check_rerun events, want at least 1")
	}
	eq(t, "rerun base_status", reruns[0]["base_status"], any(float64(0)))
	eq(t, "rerun candidate_rerun_status", reruns[0]["candidate_rerun_status"], any(float64(9)))
	eq(t, "rerun unreliable", reruns[0]["unreliable"], any(false))
}

func TestBaseRerunRunsSetupAndRefusesRegression(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Setup = []string{`sh -c 'mkdir -p .tools && echo ready > .tools/marker'`}
		c.Checks = []project.Check{
			{Name: "needs-setup", Run: `sh -c 'test -f .tools/marker || { echo TOOL-MISSING; exit 12; }; grep -qx ok status.txt || { echo CHECK-BROKEN; exit 9; }'`},
		}
	})
	e.committing(map[string]string{"status.txt": "ok\n"})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "status.txt", "content": "bad\n"}))
	f.then(sayings(5)...)
	start := e.head()
	var outcome Outcome
	a := e.reviewed(func(in *Input) { in.Outcome = &outcome })
	if a.exit != 1 {
		t.Fatalf("got exit=%d err=%v, want exit=1\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	res := e.result(id)
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
	eq(t, "outcome.UnreliableChecks", len(outcome.UnreliableChecks), 0)
	eq(t, "head", e.head(), start)
	reruns := eventsNamed(e.events(id), "unreliable_check_rerun")
	if len(reruns) == 0 {
		t.Fatalf("got 0 unreliable_check_rerun events, want at least 1")
	}
	eq(t, "rerun base_status", reruns[0]["base_status"], any(float64(0)))
	eq(t, "rerun candidate_rerun_status", reruns[0]["candidate_rerun_status"], any(float64(9)))
	eq(t, "rerun unreliable", reruns[0]["unreliable"], any(false))
}

func TestBaseRerunRunsSetupAndExcusesFailureOnSetUpBase(t *testing.T) {
	t.Parallel()
	stateFile := filepath.Join(t.TempDir(), "setup-flaky-count")
	flakyCmd := fmt.Sprintf(`sh -c 'test -f .tools/marker || { echo TOOL-MISSING; exit 12; }; n=$(cat "$1" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$1"; if [ "$n" -eq 1 ]; then echo BASELINE-OK; exit 0; fi; echo FLAKY-ON-SETUP-BASE; exit 5' _ %q`, stateFile)
	e := newEnv(t, func(c *project.Config) {
		c.Setup = []string{`sh -c 'mkdir -p .tools && echo ready > .tools/marker'`}
		c.Checks = []project.Check{
			{Name: "needs-setup", Run: flakyCmd},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "updated\n"}))
	f.then(submit(f, "approve"))
	var outcome Outcome
	a := e.reviewed(func(in *Input) { in.Outcome = &outcome })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("got exit=%d err=%v, want exit=0 err=nil\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("landed"))
	rawList, ok := res["unreliable_checks"].([]any)
	if !ok || len(rawList) != 1 {
		t.Fatalf("got unreliable_checks=%v, want 1 entry", res["unreliable_checks"])
	}
	entry := rawList[0].(map[string]any)
	eq(t, "candidate_status", entry["candidate_status"], any(float64(5)))
	eq(t, "candidate_rerun_status", entry["candidate_rerun_status"], any(float64(5)))
	eq(t, "base_status", entry["base_status"], any(float64(5)))
	contains(t, "stdout", a.out.String(), "needs-setup: passed → failed (excused; candidate=5, candidate rerun=5, base=5)")
	comp := res["check_comparison"].(map[string]any)
	checks := comp["checks"].([]any)
	after := checks[0].(map[string]any)["after"].(map[string]any)
	eq(t, "after state", after["state"], any("failed (excused)"))
	eq(t, "after candidate_status", after["candidate_status"], any(float64(5)))
	eq(t, "after candidate_rerun_status", after["candidate_rerun_status"], any(float64(5)))
	eq(t, "after base_status", after["base_status"], any(float64(5)))
}

func TestBaseRerunSetupFailureDoesNotExcuseCandidate(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Setup = []string{`sh -c 'case "$PWD" in *kogen-base-check-*) echo BASE-SETUP-BOOM; exit 19;; esac; mkdir -p .tools && echo ready > .tools/marker'`}
		c.Checks = []project.Check{
			{Name: "guard", Run: `sh -c 'test -f .tools/marker && grep -qx ok status.txt || { echo GUARD-BROKEN; exit 9; }'`},
		}
	})
	e.committing(map[string]string{"status.txt": "ok\n"})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "status.txt", "content": "bad\n"}))
	f.then(sayings(5)...)
	start := e.head()
	var outcome Outcome
	a := e.reviewed(func(in *Input) { in.Outcome = &outcome })
	if a.exit != 1 {
		t.Fatalf("got exit=%d err=%v, want exit=1\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	res := e.result(id)
	if _, present := res["unreliable_checks"]; present {
		t.Fatalf("got unreliable_checks=%v, want absent", res["unreliable_checks"])
	}
	eq(t, "outcome.UnreliableChecks", len(outcome.UnreliableChecks), 0)
	eq(t, "head", e.head(), start)
	contains(t, "stdout", a.out.String(), "base rerun setup failed")
	reruns := eventsNamed(e.events(id), "unreliable_check_rerun")
	if len(reruns) == 0 {
		t.Fatalf("got 0 unreliable_check_rerun events, want at least 1")
	}
	eq(t, "rerun base_setup_failed", reruns[0]["base_setup_failed"], any(true))
	eq(t, "rerun unreliable", reruns[0]["unreliable"], any(false))
}

func TestBaseRerunSetupFailureStillAllowsFlakyCandidateRerun(t *testing.T) {
	t.Parallel()
	stateFile := filepath.Join(t.TempDir(), "flaky-setup-fail-count")
	flakyCmd := fmt.Sprintf(`sh -c 'n=$(cat "$1" 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > "$1"; if [ "$n" -eq 2 ]; then echo FLAKY-ONCE; exit 7; fi; echo FLAKY-OK' _ %q`, stateFile)
	e := newEnv(t, func(c *project.Config) {
		c.Setup = []string{`sh -c 'case "$PWD" in *kogen-base-check-*) echo BASE-SETUP-BOOM; exit 19;; esac'`}
		c.Checks = []project.Check{
			{Name: "flaky", Run: flakyCmd},
		}
	})
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "updated\n"}))
	f.then(submit(f, "approve"))
	var outcome Outcome
	a := e.reviewed(func(in *Input) { in.Outcome = &outcome })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("got exit=%d err=%v, want exit=0 err=nil\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("landed"))
	contains(t, "stdout", a.out.String(), "base rerun setup failed")
	contains(t, "stdout", a.out.String(), "flaky: passed → failed (excused; candidate=7, candidate rerun=0, base=setup failed)")
}
