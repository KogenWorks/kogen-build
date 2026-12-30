package build

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

const provenBinary = "\x89PNG\x00\x01\n"

func (e *env) labBranch(change func()) string {
	e.t.Helper()
	if _, err := os.Stat(filepath.Join(e.root, stepsFile)); err == nil {
		e.run("git", "add", stepsFile)
		e.run("git", "commit", "-qm", "steps")
	}
	e.run("git", "remote", "add", "origin", e.root)
	e.run("git", "checkout", "-q", "-b", "lab/change")
	change()
	e.run("git", "add", "-A", "app.txt", "public", "README.md")
	e.run("git", "commit", "-qm", "lab change")
	tree := e.gitOut("rev-parse", "HEAD^{tree}")
	e.run("git", "checkout", "-q", "main")
	return tree
}

func (e *env) provenIntent(tree string, prose ...string) {
	e.t.Helper()
	e.write(project.IntentMDPath(testSlug), "# Preserve the fixture\n\nModel: not applicable — the request is the whole contract\nAcceptance:\n- "+project.FeaturePath(testSlug)+"\n- "+stepsFile+"\n\n## Request\n\nApply the change.\n\n"+strings.Join(prose, "\n")+"\n\n"+
		"```kogen-commit\nlab/change "+tree+"\n```\n")
	e.approve()
}

func (e *env) change() {
	e.write("app.txt", "proven\n")
	e.write("public/og.png", provenBinary)
	if err := os.Remove(filepath.Join(e.root, "README.md")); err != nil {
		e.t.Fatal(err)
	}
}

func TestOnlyATopLevelKogenCommitBlockNamesACommit(t *testing.T) {
	t.Parallel()
	block := "```kogen-commit\nlab/change " + strings.Repeat("0", 40) + "\n```\n"
	for _, fence := range []string{"````", "~~~"} {
		quoted := "# t\n\nModel: not applicable — the request is the whole contract\n\n## Request\n\n" + fence + "text\n" + block + fence + "\n"
		if p, err := provenRequest(quoted); p != nil || err != nil {
			t.Fatalf("%s quoted block: %v %v", fence, p, err)
		}
		p, err := provenRequest("# t\n\nModel: not applicable — the request is the whole contract\n\n## Request\n\n" + fence + "text\nx\n" + fence + "\n\n" + block)
		if err != nil || p == nil || p.Branch != "lab/change" {
			t.Fatalf("%s block after a fence: %v %v", fence, p, err)
		}
	}
}

func TestACheckThatEditsAProvenCommitStopsAsChanged(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "app", Run: "if grep -q proven app.txt; then echo more >>app.txt; fi"}}
	})
	e.provenIntent(e.labBranch(e.change))
	start := e.head()
	a := e.reviewed()
	e.refused(a, "candidate/proven_changed", start)
	eq(t, "requests", e.prov.count(), 0)
}

func TestAProvenCommitRepairsSetupOrStops(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, setup, want string }{
		{"repaired", "grep -q proven app.txt", ""},
		{"still failing", "grep -q absent app.txt", "candidate/proven_red"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, func(cfg *project.Config) { cfg.Setup = []string{c.setup} })
			e.provenIntent(e.labBranch(e.change), "This change repairs setup: the commit adds the line.")
			start := e.head()
			if c.want == "" {
				e.prov.then(submit(e.prov, "approve"))
			}
			a := e.reviewed()
			contains(t, "stdout", a.out.String(), "so the proven commit is applied")
			if c.want != "" {
				e.refused(a, c.want, start)
				eq(t, "requests", e.prov.count(), 0)
				return
			}
			if a.exit != 0 || a.err != nil {
				t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
			}
			eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
		})
	}
}

func TestAMovedHeadRefusesAProvenCommitBeforeTheCheckoutChanges(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.provenIntent(e.labBranch(e.change))
	approve := submit(e.prov, "approve")
	e.prov.then(func(w http.ResponseWriter, r *http.Request) {
		e.write("other.txt", "upstream\n")
		e.run("git", "add", "other.txt")
		e.run("git", "commit", "-qm", "someone else")
		approve(w, r)
	})
	a := e.reviewed()
	if a.exit == 0 {
		t.Fatalf("landed: %s", a.shown())
	}
	contains(t, "output", a.shown(), "candidate/proven_base: HEAD moved from ")
	eq(t, "message", e.gitOut("log", "-1", "--format=%s"), "someone else")
	eq(t, "app", e.read("app.txt"), "proven\n")
}

func TestAHeadMovedByTheBaselineCheckRefusesBeforeTheProvenCommitIsApplied(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "app", Run: "if grep -q baseline app.txt; then git commit -q --allow-empty -m moved; fi"}}
	})
	e.provenIntent(e.labBranch(e.change))
	a := e.reviewed()
	if a.exit == 0 {
		t.Fatalf("landed: %s", a.shown())
	}
	contains(t, "output", a.shown(), "candidate/proven_base: HEAD moved from ")
	eq(t, "message", e.gitOut("log", "-1", "--format=%s"), "moved")
	eq(t, "app", e.read("app.txt"), "baseline\n")
	eq(t, "requests", e.prov.count(), 0)
}

func TestAProvenCommitNeedsNoBuilderSignIn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.setRole("build", "  build: {provider: anthropic, model: claude-sonnet-5-5, effort: high}\n")
	e.run("git", "commit", "-qm", "a builder nobody signed in to")
	e.provenIntent(e.labBranch(e.change))
	e.prov.then(submit(e.prov, "approve"))
	start := e.head()
	a := e.reviewed()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
}

func (e *env) refused(a *attempt, reason, start string) {
	e.t.Helper()
	if a.exit == 0 {
		e.t.Fatalf("landed: %s", a.shown())
	}
	contains(e.t, "output", a.shown(), reason)
	eq(e.t, "head", e.head(), start)
}

func TestAProvenCommitLandsAsOneCommitWithNoBuilder(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	tree := e.labBranch(e.change)
	e.provenIntent(tree)
	f := e.prov
	f.then(submit(f, "approve"))
	start := e.head()
	a := e.reviewed()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	eq(t, "requests", f.count(), len(f.reviewRequests()))
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
	eq(t, "message", e.gitOut("log", "-1", "--format=%B"), "Preserve the fixture\n\nKogen-Intent: fixture")
	eq(t, "differs", e.gitOut("diff", "--name-only", "lab/change", "HEAD", "--", ".", ":(exclude).kogen"), "")
	eq(t, "binary", e.read("public/og.png"), provenBinary)
	eq(t, "status", e.gitOut("status", "--porcelain"), "")
	contains(t, "stdout", a.out.String(), "  build model: none, proven commit ")
}

func TestAProvenCommitThatIsNotTheNamedOneIsRefusedBeforeARun(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		prep func(e *env)
		want string
	}{
		{"wrong tree", func(e *env) {
			e.labBranch(e.change)
			e.provenIntent(strings.Repeat("0", 40))
		}, "candidate/proven_tree: lab/change holds tree "},
		{"moved base", func(e *env) {
			tree := e.labBranch(e.change)
			e.write("app.txt", "moved\n")
			e.run("git", "commit", "-qam", "moved")
			e.provenIntent(tree)
		}, "candidate/proven_base: lab/change is not one commit on "},
		{"no branch", func(e *env) {
			e.run("git", "remote", "add", "origin", e.root)
			e.provenIntent(strings.Repeat("0", 40))
		}, "environment/proven_fetch: cannot fetch lab/change from origin"},
		{"malformed", func(e *env) { e.provenIntent("nothing") }, "intent/proven_commit: the kogen-commit block must hold one line"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			c.prep(e)
			start := e.head()
			a := e.reviewed()
			e.refused(a, c.want, start)
			if len(e.runIDs()) != 0 || e.prov.count() != 0 {
				t.Fatalf("a run or request exists: %v %d", e.runIDs(), e.prov.count())
			}
		})
	}
}

func TestAProvenCommitThatFailsACheckIsRefusedWithNoModel(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "app", Run: "! grep -q proven app.txt"}}
	})
	e.provenIntent(e.labBranch(e.change))
	start := e.head()
	a := e.reviewed()
	e.refused(a, "candidate/proven_red", start)
	eq(t, "requests", e.prov.count(), 0)
}

func TestReviewRefusesABlockingFaultInAProvenCommit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.provenIntent(e.labBranch(e.change))
	f := e.prov
	f.then(submit(f, "changes", finding("blocking", "app.txt is wrong")))
	start := e.head()
	a := e.reviewed()
	e.refused(a, "candidate/review_blocked", start)
	contains(t, "review input", requestText(f.reviewRequests()[0]), "Do not edit any file")
	requests := f.count()
	r := e.resumeReviewed(e.onlyRun())
	e.refused(r, "Review blocked a proven commit", start)
	eq(t, "runs", len(e.runIDs()), 1)
	eq(t, "requests", f.count(), requests)
}

func TestAReviewRepairCannotChangeAProvenCommit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.provenIntent(e.labBranch(e.change))
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "repaired\n"}))
	f.then(submit(f, "approve"))
	start := e.head()
	a := e.reviewed()
	e.refused(a, "candidate/proven_changed", start)
}

func TestAProvenCommitWithNoScenarioIsRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, p := range []string{project.FeaturePath(testSlug), stepsFile} {
		if err := os.RemoveAll(filepath.Join(e.root, p)); err != nil {
			t.Fatal(err)
		}
	}
	tree := e.labBranch(e.change)
	e.write(project.IntentMDPath(testSlug), "# Preserve the fixture\n\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nApply the change.\n\n"+
		"```kogen-commit\nlab/change "+tree+"\n```\n")
	e.approve()
	start := e.head()
	a := e.reviewed()
	e.refused(a, "no scenario", start)
}
