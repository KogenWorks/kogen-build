package build

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestIsClearlySlowerMS(t *testing.T) {
	cases := []struct {
		name  string
		base  int64
		cand  int64
		allow int
		want  bool
	}{
		{name: "20s_to_28s_no_allow", base: 20000, cand: 28000, allow: 0, want: true},
		{name: "40s_to_43s_no_allow", base: 40000, cand: 43000, allow: 0, want: false},
		{name: "40s_to_44s_exact_10pct", base: 40000, cand: 44000, allow: 0, want: false},
		{name: "40s_to_44001ms", base: 40000, cand: 44001, allow: 0, want: true},
		{name: "5s_to_7500ms_under_3s", base: 5000, cand: 7500, allow: 0, want: false},
		{name: "5s_to_8000ms_exact_3s", base: 5000, cand: 8000, allow: 0, want: false},
		{name: "5s_to_8001ms", base: 5000, cand: 8001, allow: 0, want: true},
		{name: "20s_to_28s_allow_10s", base: 20000, cand: 28000, allow: 10, want: false},
		{name: "20s_to_33s_allow_10s_exact", base: 20000, cand: 33000, allow: 10, want: false},
		{name: "20s_to_33001ms_allow_10s", base: 20000, cand: 33001, allow: 10, want: true},
		{name: "20s_to_40s_allow_10s", base: 20000, cand: 40000, allow: 10, want: true},
		{name: "40s_to_54s_allow_10s_exact", base: 40000, cand: 54000, allow: 10, want: false},
		{name: "40s_to_54001ms_allow_10s", base: 40000, cand: 54001, allow: 10, want: true},
		{name: "faster_candidate", base: 20000, cand: 18000, allow: 0, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := isClearlySlowerMS(tc.base, tc.cand, tc.allow)
			if got != tc.want {
				t.Fatalf("got %v, want %v (base=%dms cand=%dms allow=%ds)", got, tc.want, tc.base, tc.cand, tc.allow)
			}
		})
	}
}

func TestSlowdownAllowances(t *testing.T) {
	checks := []project.Check{{Name: "unit", Run: "true"}, {Name: "vet", Run: "true"}}
	intent := strings.Join([]string{
		"# Title",
		"May add 10 seconds to check unit.",
		"May add 99 seconds to check unit.",
		"May add 5 seconds to check unknown.",
		"May add -1 seconds to check vet.",
		"May add 2.5 seconds to check vet.",
		"Prose mentioning May add 3 seconds to check vet.",
		"May add 0 seconds to check vet.",
	}, "\n")
	got := slowdownAllowances(intent, checks)
	if got["unit"] != 10 {
		t.Fatalf("unit allowance got %d, want 10", got["unit"])
	}
	if _, ok := got["unknown"]; ok {
		t.Fatalf("unexpected allowance for unknown check: %v", got)
	}
	if v, ok := got["vet"]; !ok || v != 0 {
		t.Fatalf("vet allowance got %d (ok=%v), want 0 (ok=true)", v, ok)
	}
}

func newSlowdownAttempt(t *testing.T, intentText string) *Attempt {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "file.txt")
	runGit("commit", "-m", "base")
	head := runGit("rev-parse", "HEAD")

	runDir := filepath.Join(dir, ".kogen/local/runs/testrun")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var outBuf, errBuf bytes.Buffer
	s := &sys.Session{Stdout: &outBuf, Stderr: &errBuf, Env: os.Environ()}
	repo := git.New(dir, s.Env)
	cfg := &project.Config{Checks: []project.Check{{Name: "unit", Run: "true"}}}
	run := &Run{ID: "testrun", Dir: runDir, LogPath: filepath.Join(runDir, "log.jsonl")}
	facts, err := startFacts(dir, "slowdown-test", run, cfg, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return &Attempt{
		State: State{
			Root:       dir,
			Slug:       "slowdown-test",
			Config:     cfg,
			IntentText: intentText,
			Start:      head,
			Run:        run,
		},
		s:     s,
		repo:  repo,
		facts: facts,
	}
}

func TestCheckSlowdownNoExtraRunWhenUnderMargin(t *testing.T) {
	cases := []struct {
		name string
		base int64
		cand int64
	}{
		{name: "under_3s", base: 20000, cand: 22500},
		{name: "40s_to_43s", base: 40000, cand: 43000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newSlowdownAttempt(t, "# Test")
			b.recordBaselineTime("unit", tc.base)
			b.lastPassTimes = map[string]int64{"unit": tc.cand}
			runs := 0
			b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
				runs++
				return sys.Result{}, 1000, nil
			}
			pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
			feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
			if err != nil || failed || feedback != "" {
				t.Fatalf("got feedback=%q err=%v failed=%v, want none", feedback, err, failed)
			}
			if runs != 0 {
				t.Fatalf("got %d extra runs, want 0", runs)
			}
			if len(b.CheckTimings) != 1 || b.CheckTimings[0].Status != timingPassed || b.CheckTimings[0].Measured {
				t.Fatalf("got timings %+v, want 1 unmeasured passed", b.CheckTimings)
			}
		})
	}
}

func TestCheckSlowdownBusyFirstRunPassesAlternating(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test")
	b.recordBaselineTime("unit", 20000)
	b.lastPassTimes = map[string]int64{"unit": 29000}
	var order []string
	durations := []int64{20000, 20800, 20100, 20700}
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		idx := len(order)
		if dir == b.Root {
			order = append(order, "candidate")
		} else {
			order = append(order, "base")
		}
		return sys.Result{}, durations[idx], nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || failed || feedback != "" {
		t.Fatalf("got feedback=%q err=%v failed=%v, want pass", feedback, err, failed)
	}
	wantOrder := "base,candidate,base,candidate"
	if got := strings.Join(order, ","); got != wantOrder {
		t.Fatalf("got run order %s, want %s", got, wantOrder)
	}
	if len(b.CheckTimings) != 1 || b.CheckTimings[0].Status != timingPassed || !b.CheckTimings[0].Measured {
		t.Fatalf("got timings %+v, want 1 measured passed", b.CheckTimings)
	}
	if b.CheckTimings[0].BaseMS != 20000 || b.CheckTimings[0].CandidateMS != 20700 {
		t.Fatalf("got base=%d cand=%d, want base=20000 cand=20700", b.CheckTimings[0].BaseMS, b.CheckTimings[0].CandidateMS)
	}
}

func TestCheckSlowdownRepairThenPass(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test")
	b.recordBaselineTime("unit", 20000)
	b.lastPassTimes = map[string]int64{"unit": 28000}
	durations := []int64{20000, 28000, 20100, 28200}
	call := 0
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		d := durations[call]
		call++
		return sys.Result{}, d, nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || !failed {
		t.Fatalf("first check got err=%v failed=%v, want slowdown repair", err, failed)
	}
	if b.Repairs != 0 {
		t.Fatalf("slowdown repair incremented Repairs to %d, want 0", b.Repairs)
	}
	if !b.SlowdownRepairUsed {
		t.Fatal("expected SlowdownRepairUsed to be true")
	}
	for _, want := range []string{"unit", "20.0s", "20.1s", "28.0s", "28.2s", "machine load:", "beside the others", "remove new waiting", "Do not remove, skip or weaken"} {
		if !strings.Contains(feedback, want) {
			t.Fatalf("feedback missing %q:\n%s", want, feedback)
		}
	}

	b.lastPassTimes = map[string]int64{"unit": 20500}
	pass2 := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback2, err2, failed2 := b.checkSlowdown(context.Background(), &pass2)
	if err2 != nil || failed2 || feedback2 != "" {
		t.Fatalf("after repair got feedback=%q err=%v failed=%v, want pass", feedback2, err2, failed2)
	}
	if len(b.CheckTimings) != 1 || b.CheckTimings[0].Status != timingRepaired {
		t.Fatalf("got timings %+v, want status repaired", b.CheckTimings)
	}
}

func TestCheckSlowdownRepairThenStopAndResume(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test")
	b.recordBaselineTime("unit", 20000)
	b.lastPassTimes = map[string]int64{"unit": 28000}
	call := 0
	pattern := []int64{20000, 28000, 20100, 28200}
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		d := pattern[call%len(pattern)]
		call++
		return sys.Result{}, d, nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	_, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || !failed {
		t.Fatalf("first check got err=%v failed=%v, want repair", err, failed)
	}

	pass2 := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	_, stopErr, failed2 := b.checkSlowdown(context.Background(), &pass2)
	if stopErr == nil || failed2 {
		t.Fatalf("second check got stopErr=%v failed=%v, want stop", stopErr, failed2)
	}
	var sysErr *sys.Error
	if !errors.As(stopErr, &sysErr) || sysErr.Reason != "check_slower" {
		t.Fatalf("got stopErr=%v, want check_slower", stopErr)
	}
	if !b.SlowdownStopped {
		t.Fatal("expected SlowdownStopped to be true")
	}
	if len(b.CheckTimings) != 1 || b.CheckTimings[0].Status != timingStopped {
		t.Fatalf("got timings %+v, want status stopped", b.CheckTimings)
	}

	b.LastPass = &pass2
	if _, ok, _ := b.unchangedSinceGreenPass(); ok {
		t.Fatal("unchangedSinceGreenPass must return false after slowdown stop")
	}

	pass3 := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	_, resumeStopErr, failed3 := b.checkSlowdown(context.Background(), &pass3)
	if resumeStopErr == nil || failed3 {
		t.Fatalf("resume got stopErr=%v failed=%v, want stop with no second repair", resumeStopErr, failed3)
	}
	if call != 12 {
		t.Fatalf("got %d total alternating runs across 3 checks, want 12", call)
	}
}

func TestCheckSlowdownAllowanceAllows8sRefuses20s(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test\nMay add 10 seconds to check unit.\n")
	b.recordBaselineTime("unit", 20000)
	b.lastPassTimes = map[string]int64{"unit": 28000}
	runs := []int64{20000, 28000, 20100, 28200}
	call := 0
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		d := runs[call]
		call++
		return sys.Result{}, d, nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || failed || feedback != "" {
		t.Fatalf("8s with 10s allowance got feedback=%q err=%v failed=%v, want allowed", feedback, err, failed)
	}
	if len(b.CheckTimings) != 1 || b.CheckTimings[0].Status != timingAllowed || b.CheckTimings[0].AllowedSeconds != 10 {
		t.Fatalf("got timings %+v, want allowed with 10s", b.CheckTimings)
	}

	b.lastPassTimes = map[string]int64{"unit": 40000}
	runs = []int64{20000, 40000, 20100, 40200}
	call = 0
	pass2 := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	_, err2, failed2 := b.checkSlowdown(context.Background(), &pass2)
	if err2 != nil || !failed2 {
		t.Fatalf("20s with 10s allowance got err=%v failed=%v, want slowdown repair", err2, failed2)
	}
}

func TestCheckSlowdownReusedBaselineMeasuresAlternating(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test")
	b.lastPassTimes = map[string]int64{"unit": 20000}
	runs := 0
	durations := []int64{20000, 20500, 20100, 20400}
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		d := durations[runs]
		runs++
		return sys.Result{}, d, nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || failed || feedback != "" {
		t.Fatalf("got feedback=%q err=%v failed=%v, want pass", feedback, err, failed)
	}
	if runs != 4 {
		t.Fatalf("got %d runs, want 4 alternating runs", runs)
	}
	if len(b.CheckTimings) != 1 || !b.CheckTimings[0].Measured || b.CheckTimings[0].BaseMS != 20000 {
		t.Fatalf("got timings %+v, want measured base 20000", b.CheckTimings)
	}
}

func TestCheckSlowdownFailingRunHandledAsFailure(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test")
	b.recordBaselineTime("unit", 20000)
	b.lastPassTimes = map[string]int64{"unit": 28000}
	runs := 0
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		runs++
		if runs == 2 {
			return sys.Result{Status: 1, Output: "boom\n"}, 1000, nil
		}
		return sys.Result{}, 20000, nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || !failed {
		t.Fatalf("got err=%v failed=%v, want check failure", err, failed)
	}
	if runs != 2 {
		t.Fatalf("got %d runs, want 2 (stopped on failure)", runs)
	}
	if b.SlowdownRepairUsed {
		t.Fatal("failing run must not consume the slowdown repair")
	}
	if b.Repairs != 1 {
		t.Fatalf("got Repairs=%d, want 1", b.Repairs)
	}
	if pass.Green || len(pass.Failing) != 1 || pass.Failing[0] != "unit" {
		t.Fatalf("got Green=%v Failing=%v, want false [unit]", pass.Green, pass.Failing)
	}
	if !strings.Contains(feedback, "boom") {
		t.Fatalf("feedback missing failure output:\n%s", feedback)
	}
}

func TestCheckSlowdownSkipsPreFailingCheck(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test")
	b.CheckBaseline = []verify.CommandResult{{Name: "unit", Command: "true", Status: 1}}
	b.lastPassTimes = map[string]int64{"unit": 28000}
	runs := 0
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		runs++
		return sys.Result{}, 20000, nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || failed || feedback != "" {
		t.Fatalf("got feedback=%q err=%v failed=%v, want skip", feedback, err, failed)
	}
	if runs != 0 || len(b.CheckTimings) != 0 {
		t.Fatalf("got runs=%d timings=%+v, want 0 and empty", runs, b.CheckTimings)
	}
}

func TestCheckSlowdownMovedBaseTriggersComparison(t *testing.T) {
	b := newSlowdownAttempt(t, "# Test")
	b.CheckBaselineTimes = map[string]checkTime{"unit": {Base: "old-head", WallMS: 20000, Measured: true}}
	b.lastPassTimes = map[string]int64{"unit": 20500}
	runs := 0
	durations := []int64{20000, 20500, 20100, 20400}
	b.slowdownRunner = func(command, dir string) (sys.Result, int64, error) {
		d := durations[runs]
		runs++
		return sys.Result{}, d, nil
	}
	pass := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "unit", Command: "true", Status: 0}}}
	feedback, err, failed := b.checkSlowdown(context.Background(), &pass)
	if err != nil || failed || feedback != "" {
		t.Fatalf("got feedback=%q err=%v failed=%v, want pass", feedback, err, failed)
	}
	if runs != 4 {
		t.Fatalf("got %d runs, want 4 alternating runs for moved base", runs)
	}
}
