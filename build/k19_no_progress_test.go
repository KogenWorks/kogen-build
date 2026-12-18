package build

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-executor/executor"
)

func countEvents(evs []map[string]any, name string) int {
	n := 0
	for _, ev := range evs {
		if ev["event"] == name {
			n++
		}
	}
	return n
}

// An external round that reports a Write call is verified even when it writes the same bytes, so
// the third identical red pass stops the Build.
func TestExternalNoProgressStopsOnThirdIdenticalRed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	reviews := 0
	f := newFakeExecutor(t, externalWritesApp("red\n", harnessUsage(1, 0, 1, 0)))
	f.reportsWrites = true
	f.desc.Capabilities.MaxRounds = 8
	a := e.build(withExecutor(f, &reviews))
	if a.exit != 1 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	contains(t, "stdout", a.out.String(), "candidate/executor_round_limit: identical red pass limit reached: 3 consecutive identical red passes without a verified, reviewed candidate; the candidate is left in place\n")
	contains(t, "stdout", a.out.String(), "  failing: ")
	contains(t, "stdout", a.out.String(), "  edited: app.txt\n")
	eq(t, "rounds", len(f.seen()), 3)
	eq(t, "reviews", reviews, 0)
	id := e.onlyRun()
	eq(t, "events", countEvents(e.events(id), "executor_no_progress"), 1)
	eq(t, "pass events", passEvents(t, e, id), 3)
	eq(t, "outcome", e.result(id)["outcome"], any("executor_round_limit"))
}

// The same streak on the staged path stops as executor_round_limit naming the stage and its failing check.
func TestExternalNoProgressOnTheStagedPathNamesTheStage(t *testing.T) {
	t.Parallel()
	e, _ := stagedEnv(t, []string{"echo scoped-red; exit 23"})
	e.useExecutor("")
	reviews := 0
	f := newFakeExecutor(t, externalWritesApp("red\n", harnessUsage(1, 0, 1, 0)))
	f.reportsWrites = true
	a := e.build(withExecutor(f, &reviews))
	if a.exit != 1 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	out := a.out.String()
	contains(t, "stdout", out, "candidate/executor_round_limit: ")
	contains(t, "stage line", out, "  stage: foundation\n")
	contains(t, "failing line", out, "  failing: stage-foundation-1\n")
	if strings.Contains(out, "candidate/no_progress") {
		t.Fatalf("stop output must not name no_progress:\n%s", out)
	}
	eq(t, "rounds", len(f.seen()), 3)
	eq(t, "reviews", reviews, 0)
	id := e.onlyRun()
	eq(t, "events", countEvents(e.events(id), "executor_no_progress"), 1)
	eq(t, "outcome", e.result(id)["outcome"], any("executor_round_limit"))
}

func TestExternalRoundsWithoutEditsGetANoticeThenStopAsNoProgress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	reviews := 0
	f := newFakeExecutor(t, externalWritesApp("red\n", harnessUsage(1, 0, 1, 0)))
	a := e.build(withExecutor(f, &reviews))
	if a.exit != 1 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	contains(t, "stdout", a.out.String(), "candidate/no_progress: no edits: round 5 made no edits after the builder was told round 4 made none;")
	contains(t, "limit", a.out.String(), "unchanged red-tree rounds limit: 2")
	seen := f.seen()
	eq(t, "rounds", len(seen), 5)
	eq(t, "conversations", len(f.tasks), 2)
	contains(t, "round 3 input", seen[2].Feedback, "Round 2 made no edits:")
	contains(t, "round 3 unmet", seen[2].Feedback, "failed: First (line 2)")
	contains(t, "round 5 input", seen[4].Feedback, "Round 4 made no edits:")
	contains(t, "round 5 unmet", seen[4].Feedback, "failed: First (line 2)")
	contains(t, "recovery diff", f.tasks[1].Brief.Dynamic, "app.txt")
	contains(t, "recovery unmet", f.tasks[1].Brief.Dynamic, "failed: First (line 2)")
	eq(t, "reviews", reviews, 0)
	id := e.onlyRun()
	checkUnsupportedBuilder(t, e, id, a.out.String())
	eq(t, "pass events", passEvents(t, e, id), 1)
	eq(t, "outcome", e.result(id)["outcome"], any("no_progress"))
}

func TestAnInvalidExternalBlockerClaimWithoutEditsGetsTheNoteThenTheNotice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		switch n {
		case 1:
			return externalWritesApp("red\n", executor.Usage{})(n, ctx, root, in)
		case 2:
			return executor.RoundResult{Ending: executor.EndBlocker, Claim: "blocked",
				Blocker: &executor.BlockerClaim{Paths: []string{"app.txt"}, Reason: "r", Evidence: "e"}}, nil
		}
		return executor.RoundResult{Ending: executor.EndNoCall, Claim: "nothing"}, nil
	})
	f.desc.Capabilities.Blocker = true
	a := e.build(withExecutor(f, nil))
	if a.exit != 1 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	seen := f.seen()
	eq(t, "rounds", len(seen), 5)
	eq(t, "conversations", len(f.tasks), 2)
	contains(t, "round 3 blocker note", seen[2].Feedback, invalidBlockerMessage+"\n\nRound 2 made no edits:")
	contains(t, "round 3 unmet", seen[2].Feedback, "failed: First (line 2)")
	contains(t, "stdout", a.out.String(), "candidate/no_progress: no edits: round 5 made no edits after the builder was told round 4 made none;")
	eq(t, "pass events", passEvents(t, e, e.onlyRun()), 1)
}

func TestExternalNoProgressResetsWhenTheTreeChanges(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	reviews := 0
	f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		content := "red\n"
		if n%2 == 0 {
			content = "red\nextra\n"
		}
		return externalWritesApp(content, harnessUsage(1, 0, 1, 0))(n, ctx, root, in)
	})
	f.reportsWrites = true
	f.desc.Capabilities.MaxRounds = 4
	a := e.build(withExecutor(f, &reviews))
	if a.exit != 1 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "rounds", len(f.seen()), 4)
	eq(t, "events", countEvents(e.events(e.onlyRun()), "executor_no_progress"), 0)
	eq(t, "outcome", e.result(e.onlyRun())["outcome"], any("no_progress"))
}

func TestExternalRepeatedFailureWithFreshTreesStops(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		return externalWritesApp(fmt.Sprintf("red\n%d\n", n), executor.Usage{})(n, ctx, root, in)
	})
	f.reportsWrites = true
	a := e.build(withExecutor(f, nil))
	eq(t, "exit", a.exit, 1)
	id := e.onlyRun()
	eq(t, "passes", passEvents(t, e, id), 4)
	eq(t, "rounds", len(f.seen()), 4)
	contains(t, "diagnostic", a.out.String(), "candidate/no_progress")
	contains(t, "limit", a.out.String(), "identical failure pass limit: 4")
	contains(t, "scenario", a.out.String(), "First (line 2)")
	events := eventsNamed(e.events(id), "no_progress")
	if len(events) != 1 {
		t.Fatalf("events %v", events)
	}
	eq(t, "count", events[0]["count"], any(float64(4)))
	if fp, ok := events[0]["fingerprint"].(string); !ok || len(fp) != 64 {
		t.Fatalf("fingerprint %v", events[0]["fingerprint"])
	}
	b, _ := json.Marshal(events[0]["failing"])
	eq(t, "failing", string(b), `["acceptance"]`)
}

func checkUnsupportedBuilder(t *testing.T, e *env, id, output string) {
	t.Helper()
	facts := e.jsonFile(filepath.Join(e.root, ".kogen/local/facts", id+".json"))
	eq(t, "resume status", facts["resume_status"], any("unsupported"))
	why, err := CheckpointBuilderRefusal(e.runPath(id, "checkpoint.json"))
	if err != nil || why == "" {
		t.Fatalf("missing refusal from stored checkpoint: %q %v", why, err)
	}
	contains(t, "refusal", output, why)
	contains(t, "recovery", output, "inspect the preserved candidate or start a fresh Build")
	if strings.Contains(output, "kogen intent resume ") {
		t.Errorf("unsupported resume in stop: %s", output)
	}
	index := e.jsonFile(filepath.Join(e.root, ".kogen/local/completion.json"))
	eq(t, "resume candidates", len(index["resume"].([]any)), 0)
	eq(t, "inspect candidates", len(index["inspect"].([]any)), 1)
}
