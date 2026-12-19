package build

import (
	"strings"
	"testing"
)

// repairThenApprove is a review that repairs app.txt to a tree the fixture's checks reject and
// approves it: the final verification is red and goes back to the same reviewer.
func repairThenApprove(f *fakeProvider) handler {
	return f.calls(append(writeApp("red\n"), "submit_review", map[string]any{"verdict": "approve", "findings": []any{}})...)
}

func rejectedApprove(f *fakeProvider) handler {
	return submit(f, "approve", finding("blocking", "An approve verdict cannot contain a blocking finding."))
}

func (e *env) childRun(parent string) string {
	e.t.Helper()
	for _, id := range e.runIDs() {
		if id != parent {
			return id
		}
	}
	e.t.Fatal("no resumed run")
	return ""
}

// TestKReviewInvalidResumeRepaired: a native review that had repaired (its own pass is red) and
// then ended without a valid verdict stops with a review-only checkpoint of the builder's green
// pass, keeping the red repair. Its resume verifies the retained repair, which is still red, so
// it stops without a fresh review or a commit, leaving the repair and the checkpoint in place.
func TestKReviewInvalidResumeRepaired(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	f.then(landScript(f)...)
	f.then(repairThenApprove(f), rejectedApprove(f), rejectedApprove(f), rejectedApprove(f), rejectedApprove(f))
	start := e.head()
	a := e.reviewed()
	wantStop(t, a, "candidate/review_invalid")
	if strings.Contains(a.shown(), "provider ignored forced submit_review") {
		t.Fatalf("invalid verdict mislabeled as provider fault: %s", a.shown())
	}
	id := e.onlyRun()

	eq(t, "stage", e.checkpointStage(id), StageReviewOnly)
	cont, _ := sessionOfRun(t, e, id)
	pass := cont["pass"].(map[string]any)
	eq(t, "the checkpoint pass is the builder's pass 1", pass["n"], any(float64(1)))
	eq(t, "green", pass["green"], any(true))
	_, state := e.checkpoint(id)
	rr := state["review_retry"].(map[string]any)
	eq(t, "retry record tree", rr["tree"], pass["tree"])
	invalid := rr["invalid"].([]any)
	eq(t, "the review is the only invalid one", len(invalid), 1)
	eq(t, "next", invalid[0].(map[string]any)["next"], any("stop"))
	only := eventsNamed(e.events(id), "review_only")
	eq(t, "review-only events", len(only), 1)
	eq(t, "eligible", only[0]["eligible"], any(true))
	eq(t, "tree", only[0]["tree"], pass["tree"])
	eq(t, "no automatic fresh review for a review that repaired", len(eventsNamed(e.events(id), "review_retry")), 0)
	eq(t, "the reviewer's repair is left in place", e.read("app.txt"), "red\n")
	eq(t, "head", e.head(), start)

	f.then(submit(f, "approve", finding("note", "fine")))
	requests := f.count()
	r := e.resumeReviewed(id)
	wantStop(t, r, "candidate/review_repair_unverified")
	child := e.childRun(id)
	eq(t, "the red repair is retained, not discarded", e.read("app.txt"), "red\n")
	eq(t, "head", e.head(), start)
	eq(t, "no commit of unverified work", e.commitsSince(start), "0")
	eq(t, "the review-only checkpoint is retained", e.checkpointStage(child), StageReviewOnly)
	eq(t, "discard events", len(eventsNamed(e.events(child), "review_edits_discarded")), 0)
	eq(t, "no fresh review of unverified work", len(eventsNamed(e.events(child), "review_retry")), 0)
	eq(t, "no fresh reviewer request", f.count(), requests)
	res := e.result(child)
	eq(t, "the retained repair was verified red", res["passes"], any(float64(3)))
	eq(t, "no fresh review", res["reviews"], any(float64(1)))
}

// TestKReviewInvalidResumeNativeBase: an interrupted native review with a recorded base keeps
// the repair at a review-only checkpoint; resume stops if that repair is still red. A legacy
// review checkpoint without a recorded base cannot be converted after an invalid verdict.
func TestKReviewInvalidResumeNativeBase(t *testing.T) {
	t.Parallel()
	interrupted := func(t *testing.T) (*env, string, map[string]any, map[string]any) {
		e := newEnv(t)
		f := e.prov
		f.then(landScript(f)...)
		opened := make(chan struct{})
		f.then(repairThenApprove(f), hang(opened))
		a, done := e.startReviewed()
		<-opened
		id := e.onlyRun()
		doc, state := e.checkpoint(id)
		a.s.Interrupt("SIGINT")
		<-done
		eq(t, "exit", a.exit, 130)
		eq(t, "stage", e.checkpointStage(id), StageReviewOnly)
		return e, id, doc, state
	}

	t.Run("the recorded base survives the resume", func(t *testing.T) {
		t.Parallel()
		e, id, _, _ := interrupted(t)
		requests := e.prov.count()
		wantStop(t, e.resumeReviewed(id), "candidate/review_repair_unverified")
		child := e.childRun(id)
		eq(t, "stage", e.checkpointStage(child), StageReviewOnly)
		eq(t, "repair retained", e.read("app.txt"), "red\n")
		eq(t, "no fresh reviewer", e.prov.count(), requests)
	})

	t.Run("a repaired session without a recorded base has none", func(t *testing.T) {
		t.Parallel()
		e, id, doc, state := interrupted(t)
		delete(state["continuation"].(map[string]any), "base")
		doc["state"] = state
		e.writeCheckpoint(id, doc)
		f := e.prov
		f.replace(rejectedApprove(f))
		f.then(rejectedApprove(f), rejectedApprove(f), rejectedApprove(f))
		wantStop(t, e.resumeReviewed(id), "candidate/review_invalid")
		child := e.childRun(id)
		if stage := e.checkpointStage(child); stage == StageReviewOnly {
			t.Fatalf("a review-only checkpoint without a base: stage %q", stage)
		}
		only := eventsNamed(e.events(child), "review_only")
		eq(t, "review-only events", len(only), 1)
		eq(t, "eligible", only[0]["eligible"], any(false))
		if why, _ := only[0]["why"].(string); !strings.Contains(why, "already had a verdict judged") {
			t.Fatalf("why = %q", why)
		}
	})
}
