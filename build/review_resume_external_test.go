package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/sys"
)

// An external executor's builder no longer blocks resuming a review stage, and a stopped
// external review resumes as one fresh review of the green pass it started from.

func cpContinuation(e *env, id string) map[string]any {
	_, state := e.checkpoint(id)
	c, _ := state["continuation"].(map[string]any)
	return c
}

// redReviewer edits app.txt to a red tree and approves it in every round.
func redReviewer(t *testing.T) func(int, string, executor.Input, executor.Task) (executor.RoundResult, error) {
	return func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		lineupWriteApp(t, root, "red\n")
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
}

func TestExternalReviewCheckpointsRecordTheGreenBase(t *testing.T) {
	t.Parallel()
	t.Run("an external review keeps its base through failed repairs", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.useLineup("")
		f := newLineupExec(t)
		f.reviewMax = intp(2)
		f.review = redReviewer(t)
		wantStop(t, e.build(withLineup(f)), "candidate/executor_round_limit")
		c := cpContinuation(e, e.onlyRun())
		// The review saves the stage `review` after each repair round, so the stopped review is
		// at `review`, not at `review_verify`.
		eq(t, "stage", c["stage"], any("review"))
		base, pass := c["base"].(map[string]any), c["pass"].(map[string]any)
		if base == nil || base["green"] != true {
			t.Fatalf("no green base: %v", c)
		}
		if pass["green"] == true || pass["n"] == base["n"] || pass["tree"] == base["tree"] {
			t.Fatalf("the current pass is not a later red pass: base %v pass %v", base, pass)
		}
	})
	t.Run("a native review records the green base", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		f := e.prov
		f.then(landScript(f)...)
		f.then(submit(f, "changes", finding("blocking", "app.txt is wrong")))
		wantStop(t, e.reviewed(), "candidate/review_blocked")
		c := cpContinuation(e, e.onlyRun())
		eq(t, "stage", c["stage"], any("review_verify"))
		base, ok := c["base"].(map[string]any)
		if !ok || base["green"] != true {
			t.Fatalf("a native review checkpoint carries no green base: %v", c)
		}
		eq(t, "the base is the pass under review", jsonOf(base), jsonOf(c["pass"]))
	})
}

func TestExternalReviewResumeStartsOneFreshReviewOfTheBase(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useLineup("")
	start := e.head()
	f := newLineupExec(t)
	f.reviewMax = intp(2)
	f.review = redReviewer(t)
	wantStop(t, e.build(withLineup(f)), "candidate/executor_round_limit")
	id := e.onlyRun()
	eq(t, "stopped review's edit", e.read("app.txt"), "red\n")
	parent := e.result(id)

	g := newLineupExec(t)
	g.build = func(n int, root string, in executor.Input) (executor.RoundResult, error) {
		t.Error("a resumed review stage ran the builder")
		return executor.RoundResult{}, executor.Fail(executor.ReasonProtocol, "builder")
	}
	g.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
	r := e.resume(id, func(in *ResumeInput) {
		in.External = func(project.Role) (executor.Executor, error) { return g, nil }
		in.Reviewer = nil
	})
	eq(t, "resume exit", r.exit, 0)
	out := r.out.String()
	contains(t, "stdout", out, "review 1 by executor claude-code cannot be continued (resume capability: none); starting fresh review 2 of the green candidate verified in pass 1, with no builder round and no rerun of its checks")
	contains(t, "stdout", out, "discarded review 1's uncommitted edits, which are not part of that green candidate: app.txt")
	eq(t, "landed app.txt", e.gitOut("show", "HEAD:app.txt"), "candidate")
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
	eq(t, "review sessions", len(g.starts[executor.RoleReview]), 1)
	eq(t, "builder sessions", len(g.starts[executor.RoleBuild]), 0)
	eq(t, "no native request", e.prov.count(), 0)
	child := ""
	for _, other := range e.runIDs() {
		if other != id {
			child = other
		}
	}
	res := e.result(child)
	eq(t, "passes rerun", res["passes"], parent["passes"])
	eq(t, "reviews", res["reviews"], any(float64(2)))
	discarded := eventsNamed(e.events(child), "review_edits_discarded")
	eq(t, "discard events", len(discarded), 1)
	eq(t, "discarded review", discarded[0]["review"], any(float64(1)))
}

func TestExternalReviewResumeRefusals(t *testing.T) {
	t.Parallel()
	t.Run("a checkpoint without a complete green base is refused", func(t *testing.T) {
		t.Parallel()
		for name, mutate := range map[string]func(c map[string]any){
			"absent":    func(c map[string]any) { delete(c, "base") },
			"not green": func(c map[string]any) { c["base"].(map[string]any)["green"] = false },
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				e := newEnv(t)
				e.useLineup("")
				f := newLineupExec(t)
				f.reviewMax = intp(2)
				f.review = redReviewer(t)
				wantStop(t, e.build(withLineup(f)), "candidate/executor_round_limit")
				id := e.onlyRun()
				doc, state := e.checkpoint(id)
				mutate(state["continuation"].(map[string]any))
				e.writeCheckpoint(id, doc)
				before, _ := os.ReadFile(e.runPath(id, "checkpoint.json"))
				g := newLineupExec(t)
				r := e.resume(id, func(in *ResumeInput) {
					in.External = func(project.Role) (executor.Executor, error) { return g, nil }
					in.Reviewer = nil
				})
				se := wantRefused(t, r)
				contains(t, "refusal", se, "review 1 by executor claude-code cannot be continued (resume capability: none) and this checkpoint records no complete green pass that review started from")
				after, _ := os.ReadFile(e.runPath(id, "checkpoint.json"))
				if string(after) != string(before) || e.read("app.txt") != "red\n" || len(e.runIDs()) != 1 || len(g.starts[executor.RoleReview]) != 0 {
					t.Fatal("the refused resume changed something")
				}
			})
		}
	})
	t.Run("a blocker at review_retry_verify is refused", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.useLineup("")
		f := newLineupExec(t)
		f.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
			return executor.RoundResult{Structured: verdictJSON("changes", blockingFinding)}, nil
		}
		wantStop(t, e.build(withLineup(f)), "candidate/review_blocked")
		id := e.onlyRun()
		doc, state := e.checkpoint(id)
		state["continuation"].(map[string]any)["stage"] = "review_retry_verify"
		e.writeCheckpoint(id, doc)
		r := e.resume(id, func(in *ResumeInput) {
			in.External = func(project.Role) (executor.Executor, error) { return f, nil }
			in.Reviewer = nil
		})
		contains(t, "refusal", wantRefused(t, r), "ended with a blocking finding that only that reviewer's own new decision can clear")
	})
}

// wantRefused asserts candidate/resume_refused and returns its detail.
func wantRefused(t *testing.T, a *attempt) string {
	t.Helper()
	se, ok := sys.AsError(a.err)
	if !ok || se.Class != "candidate" || se.Reason != "resume_refused" {
		t.Fatalf("error %v\n%s", a.err, a.shown())
	}
	return se.Detail
}

// A claude-code builder with a native reviewer, stopped while the reviewer's approved repair is
// verified finally: the builder has finished, so the resume lands the repair as a native
// Build's does, without a builder session or a new request.
func TestExternalBuilderReviewStageResumes(t *testing.T) {
	t.Parallel()
	paused := filepath.Join(t.TempDir(), "paused")
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "pause", Run: "if grep -qx 'reviewer repair' app.txt && ! test -f '" + paused + "'; then touch '" + paused + "'; sleep 600; fi"}}
	})
	e.useExecutor("")
	fx := newFakeExecutor(t, externalWritesApp("candidate\n", harnessUsage(1, 0, 1, 0)))
	p := e.prov
	p.then(p.calls(append(writeApp("reviewer repair\n"), "submit_review", map[string]any{"verdict": "approve", "findings": []any{}})...))
	a, done := e.start(func(in *Input) {
		in.External = func(project.Role) (executor.Executor, error) { return fx, nil }
		in.Reviewer = nil
	})
	t.Cleanup(func() { a.s.Interrupt("SIGTERM"); <-done })
	waitForRunning(t, paused, done, a)
	a.s.Interrupt("SIGTERM")
	<-done
	id := e.onlyRun()
	eq(t, "stage", cpContinuation(e, id)["stage"], any("review_verify"))
	facts := e.jsonFile(filepath.Join(e.root, ".kogen/local/facts", id+".json"))
	eq(t, "review resume status", facts["resume_status"], any("potentially_available"))
	if why, err := CheckpointBuilderRefusal(e.runPath(id, "checkpoint.json")); err != nil || why != "" {
		t.Fatalf("finished builder prevented review resume: %q %v", why, err)
	}
	requests, builds := p.count(), len(fx.tasks)
	r := e.resume(id, func(in *ResumeInput) {
		in.External = func(project.Role) (executor.Executor, error) { return fx, nil }
		in.Reviewer = nil
	})
	eq(t, "resume exit", r.exit, 0)
	if !strings.Contains(r.out.String(), "landed fixture ") {
		t.Fatalf("not landed:\n%s", r.shown())
	}
	eq(t, "landed app.txt", e.gitOut("show", "HEAD:app.txt"), "reviewer repair")
	eq(t, "new requests", p.count()-requests, 0)
	eq(t, "new builder sessions", len(fx.tasks)-builds, 0)
}

func completionHasRun(list any, id string) bool {
	items, _ := list.([]any)
	for _, it := range items {
		m, _ := it.(map[string]any)
		if m["run_id"] == id {
			return true
		}
	}
	return false
}

func TestExternalReviewInspectAgreesWithResume(t *testing.T) {
	t.Parallel()
	t.Run("blocked external review with native builder", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.setRole("review", "  review:\n    executor: claude-code\n    model: claude-opus-5-5\n    effort: xhigh\n")
		e.run("git", "commit", "-qm", "external review")
		e.approve()
		e.prov.then(landScript(e.prov)...)
		f := newLineupExec(t)
		f.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
			return executor.RoundResult{Structured: verdictJSON("changes", blockingFinding)}, nil
		}
		wantStop(t, e.build(withLineup(f)), "candidate/review_blocked")
		id := e.onlyRun()
		facts := e.jsonFile(filepath.Join(e.root, ".kogen/local/facts", id+".json"))
		eq(t, "facts resume_status", facts["resume_status"], any("unsupported"))
		blockers, _ := facts["blockers"].([]any)
		eq(t, "blockers count", len(blockers), 1)
		blocker, _ := blockers[0].(map[string]any)
		eq(t, "blocker severity", blocker["severity"], any("blocking"))
		catalog := e.jsonFile(filepath.Join(e.root, ".kogen/local/catalog.json"))
		catEntry, _ := catalog[id].(map[string]any)
		eq(t, "catalog resume_status", catEntry["resume_status"], any("unsupported"))
		completion := e.jsonFile(filepath.Join(e.root, ".kogen/local/completion.json"))
		eq(t, "completion resume", completionHasRun(completion["resume"], id), false)
		eq(t, "completion inspect", completionHasRun(completion["inspect"], id), true)
		why, err := CheckpointBuilderRefusal(e.runPath(id, "checkpoint.json"))
		if err != nil {
			t.Fatalf("CheckpointBuilderRefusal got err %v, want nil", err)
		}
		if why == "" {
			t.Fatalf("CheckpointBuilderRefusal got empty string, want non-empty refusal")
		}
		detail := wantRefused(t, e.resume(id, withLineupResume(f)))
		contains(t, "resume detail", detail, why)
	})

	t.Run("checkpoint refusal matches resume refusal", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name   string
			setup  func(t *testing.T, e *env) string
			mutate func(state map[string]any)
			phrase string
		}{
			{
				name: "missing base",
				setup: func(t *testing.T, e *env) string {
					t.Helper()
					e.useLineup("")
					f := newLineupExec(t)
					f.reviewMax = intp(2)
					f.review = redReviewer(t)
					wantStop(t, e.build(withLineup(f)), "candidate/executor_round_limit")
					return e.onlyRun()
				},
				mutate: func(state map[string]any) {
					delete(state["continuation"].(map[string]any), "base")
				},
				phrase: "records no complete green pass that review started from",
			},
			{
				name: "unreadable saved review state",
				setup: func(t *testing.T, e *env) string {
					t.Helper()
					e.useLineup("")
					f := newLineupExec(t)
					f.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
						return executor.RoundResult{Structured: verdictJSON("changes", blockingFinding)}, nil
					}
					wantStop(t, e.build(withLineup(f)), "candidate/review_blocked")
					return e.onlyRun()
				},
				mutate: func(state map[string]any) {
					state["continuation"].(map[string]any)["review"] = "not-a-session"
				},
				phrase: "its saved state cannot be read",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				e := newEnv(t)
				id := tc.setup(t, e)
				doc, state := e.checkpoint(id)
				tc.mutate(state)
				e.writeCheckpoint(id, doc)
				why, err := CheckpointBuilderRefusal(e.runPath(id, "checkpoint.json"))
				if err != nil {
					t.Fatalf("CheckpointBuilderRefusal got err %v, want nil", err)
				}
				contains(t, "checkpoint refusal", why, tc.phrase)
				detail := wantRefused(t, e.resume(id, withLineupResume(newLineupExec(t))))
				contains(t, "resume detail", detail, why)
			})
		}
	})

	t.Run("resumable external review stays potentially_available", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.useLineup("")
		start := e.head()
		f := newLineupExec(t)
		f.reviewMax = intp(2)
		f.review = redReviewer(t)
		wantStop(t, e.build(withLineup(f)), "candidate/executor_round_limit")
		id := e.onlyRun()
		facts := e.jsonFile(filepath.Join(e.root, ".kogen/local/facts", id+".json"))
		eq(t, "facts resume_status", facts["resume_status"], any("potentially_available"))
		catalog := e.jsonFile(filepath.Join(e.root, ".kogen/local/catalog.json"))
		catEntry, _ := catalog[id].(map[string]any)
		eq(t, "catalog resume_status", catEntry["resume_status"], any("potentially_available"))
		completion := e.jsonFile(filepath.Join(e.root, ".kogen/local/completion.json"))
		eq(t, "completion resume", completionHasRun(completion["resume"], id), true)
		eq(t, "completion inspect", completionHasRun(completion["inspect"], id), true)
		why, err := CheckpointBuilderRefusal(e.runPath(id, "checkpoint.json"))
		if err != nil || why != "" {
			t.Fatalf("CheckpointBuilderRefusal got (%q, %v), want (\"\", nil)", why, err)
		}
		g := newLineupExec(t)
		g.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
			return executor.RoundResult{Structured: verdictJSON("approve")}, nil
		}
		r := e.resume(id, withLineupResume(g))
		eq(t, "resume exit", r.exit, 0)
		eq(t, "commits", e.commitsSince(start), "1")
	})
}
