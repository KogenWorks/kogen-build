package build

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/sys"
)

func TestExternalRecoveryRecoversToGreenAndSumsUsage(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "check-one", Run: "grep -qx candidate app.txt || { echo check-one-failed; exit 1; }"},
			{Name: "check-two", Run: "grep -qx candidate app.txt || { echo check-two-failed; exit 1; }"},
		}
	})
	e.useExecutor("")
	start := e.head()
	reviews := 0
	var round atomic.Int32
	f := newFakeExecutor(t, func(_ int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		switch n := round.Add(1); n {
		case 1:
			writeFile(t, filepath.Join(root, "app.txt"), "red\n", 0o644)
			return executor.RoundResult{Ending: executor.EndFinish, Claim: "red", Usage: harnessUsage(110, 10, 20, 0.125)}, nil
		case 2, 3:
			return executor.RoundResult{Ending: executor.EndNoCall, Claim: "noop", Usage: harnessUsage(55, 5, 10, 0.0625)}, nil
		case 4:
			writeFile(t, filepath.Join(root, "app.txt"), "candidate\n", 0o644)
			return executor.RoundResult{Ending: executor.EndFinish, Claim: "green", Usage: harnessUsage(220, 20, 40, 0.25)}, nil
		default:
			t.Fatalf("unexpected round %d", n)
			return executor.RoundResult{}, nil
		}
	})
	a := e.build(withExecutor(f, &reviews))
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "starts", len(f.tasks), 2)
	eq(t, "closed", f.closed, 2)
	eq(t, "rounds", len(f.seen()), 4)
	eq(t, "reviews", reviews, 1)
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
	eq(t, "committed app.txt", e.gitOut("show", "HEAD:app.txt"), "candidate")

	seen := f.seen()
	for _, idx := range []int{1, 2} {
		for _, want := range []string{"First (line 2)", "check-one", "check-two"} {
			contains(t, "feedback", seen[idx].Feedback, want)
		}
	}
	for _, want := range []string{"# Intent: Preserve the fixture", "# Protected paths", "app.txt", "First (line 2)", "check-one", "check-two"} {
		contains(t, "recovery brief", f.tasks[1].Brief.Stable+f.tasks[1].Brief.Dynamic, want)
	}

	id := e.onlyRun()
	eq(t, "outcome", e.result(id)["outcome"], any("landed"))
	eq(t, "pass events", passEvents(t, e, id), 2)
	ex := e.result(id)["executor"].(map[string]any)
	eq(t, "executor rounds", ex["rounds"], any(float64(4)))
	u := ex["usage"].(map[string]any)
	eq(t, "usage input", u["input"], any(float64(440)))
	eq(t, "usage cached", u["cached"], any(float64(40)))
	eq(t, "usage output", u["output"], any(float64(80)))
	cost, ok := u["cost_usd"].(float64)
	if !ok || math.Abs(cost-0.5) > 1e-9 {
		t.Fatalf("usage cost_usd = %v, want 0.5", u["cost_usd"])
	}
	contains(t, "stdout usage", a.out.String(), "input=440 cached=40 output=80")
	contains(t, "stdout cost", a.out.String(), "$0.5000")
}

func TestExternalRecoveryInterruptPreservesCustody(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "check-one", Run: "grep -qx candidate app.txt || { echo check-one-failed; exit 1; }"},
			{Name: "check-two", Run: "grep -qx candidate app.txt || { echo check-two-failed; exit 1; }"},
		}
	})
	e.useExecutor("")
	start := e.head()
	inRound := make(chan struct{})
	reviews := 0
	var round atomic.Int32
	f := newFakeExecutor(t, func(_ int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		switch n := round.Add(1); n {
		case 1:
			writeFile(t, filepath.Join(root, "app.txt"), "red\n", 0o644)
			return executor.RoundResult{Ending: executor.EndFinish, Claim: "red", Usage: harnessUsage(100, 10, 20, 0.125)}, nil
		case 2, 3:
			return executor.RoundResult{Ending: executor.EndNoCall, Claim: "noop", Usage: harnessUsage(50, 5, 10, 0.0625)}, nil
		case 4:
			close(inRound)
			<-ctx.Done()
			return executor.RoundResult{}, context.Cause(ctx)
		default:
			t.Fatalf("unexpected round %d", n)
			return executor.RoundResult{}, nil
		}
	})
	a, done := e.start(withExecutor(f, &reviews))
	select {
	case <-inRound:
		a.s.Interrupt("SIGTERM")
		<-done
	case <-done:
	}
	eq(t, "exit", a.exit, 143)
	var interrupted *sys.Interrupted
	if !errors.As(a.err, &interrupted) || interrupted.Signal != "SIGTERM" {
		t.Fatalf("error %v, want SIGTERM *sys.Interrupted", a.err)
	}
	eq(t, "starts", len(f.tasks), 2)
	eq(t, "closed", f.closed, 2)
	eq(t, "reviews", reviews, 0)
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "0")
	eq(t, "app.txt", e.read("app.txt"), "red\n")
	id := e.onlyRun()
	_, state := e.checkpoint(id)
	c := state["continuation"].(map[string]any)
	eq(t, "interrupted stage", c["stage"], any(StageTool))
	eq(t, "interrupted owner", c["owner"], any("build"))
}

func TestExternalRecoveryRespectsMaxRounds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	reviews := 0
	f := newFakeExecutor(t, externalWritesApp("red\n", harnessUsage(1, 0, 1, 0)))
	f.desc.Capabilities.MaxRounds = 3
	a := e.build(withExecutor(f, &reviews))
	if a.exit != 1 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "starts", len(f.tasks), 1)
	eq(t, "closed", f.closed, 1)
	eq(t, "rounds", len(f.seen()), 3)
	eq(t, "reviews", reviews, 0)
	contains(t, "stdout", a.out.String(), "candidate/executor_round_limit")
}
