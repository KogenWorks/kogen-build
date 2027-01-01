package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

const (
	provenBinary    = "\x89PNG\x00\x01\n"
	provenPatchName = "change.patch"
)

func (e *env) labPatch(change func()) string {
	e.t.Helper()
	if _, err := os.Stat(filepath.Join(e.root, stepsFile)); err == nil {
		e.run("git", "add", stepsFile)
		e.run("git", "commit", "-qm", "steps")
	}
	start := e.head()
	change()
	e.run("git", "add", "-A", "app.txt", "public", "README.md")
	tree := e.gitOut("write-tree")
	patch := e.gitOutRaw("diff", "--binary", "--cached")
	e.run("git", "reset", "-q", "--hard", start)
	e.write(provenPatchName, patch)
	return tree
}

func (e *env) labFormatPatch(change func()) string {
	e.t.Helper()
	if _, err := os.Stat(filepath.Join(e.root, stepsFile)); err == nil {
		e.run("git", "add", stepsFile)
		e.run("git", "commit", "-qm", "steps")
	}
	start := e.head()
	change()
	e.run("git", "add", "-A", "app.txt", "public", "README.md")
	e.run("git", "commit", "-qm", "proven change")
	tree := e.gitOut("rev-parse", "HEAD^{tree}")
	patch := e.gitOutRaw("format-patch", "-1", "--binary", "--stdout", "HEAD")
	e.run("git", "reset", "-q", "--hard", start)
	e.write(provenPatchName, patch)
	return tree
}

func (e *env) gitOutRaw(args ...string) string {
	e.t.Helper()
	out := e.run("git", args...)
	return out
}

func (e *env) markProvided(rel string) {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.root, rel))
	if err != nil {
		e.t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	dir := filepath.Join(e.gitOut("rev-parse", "--git-dir"), providedDir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(e.root, dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]string{rel: hex.EncodeToString(sum[:])})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, testSlug+".json"), raw, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) provenIntentFor(patch, tree string, prose ...string) {
	e.t.Helper()
	e.write(project.IntentMDPath(testSlug), "# Preserve the fixture\n\nModel: not applicable — the request is the whole contract\nAcceptance:\n- "+project.FeaturePath(testSlug)+"\n- "+stepsFile+"\n\n## Request\n\nApply the change.\n\n"+strings.Join(prose, "\n")+"\n\n"+
		"```kogen-commit\n"+patch+" "+tree+"\n```\n")
	e.approve()
}

func (e *env) provenIntent(tree string, prose ...string) {
	e.t.Helper()
	e.provenIntentFor(provenPatchName, tree, prose...)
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
	block := "```kogen-commit\n" + provenPatchName + " " + strings.Repeat("0", 40) + "\n```\n"
	for _, fence := range []string{"````", "~~~"} {
		quoted := "# t\n\nModel: not applicable — the request is the whole contract\n\n## Request\n\n" + fence + "text\n" + block + fence + "\n"
		if p, err := provenRequest(quoted); p != nil || err != nil {
			t.Fatalf("%s quoted block: %v %v", fence, p, err)
		}
		p, err := provenRequest("# t\n\nModel: not applicable — the request is the whole contract\n\n## Request\n\n" + fence + "text\nx\n" + fence + "\n\n" + block)
		if err != nil || p == nil || p.Patch != provenPatchName {
			t.Fatalf("%s block after a fence: %v %v", fence, p, err)
		}
	}
}

func TestACheckThatEditsAProvenCommitStopsAsChanged(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "app", Run: "if grep -q proven app.txt; then echo more >>app.txt; fi"}}
	})
	e.provenIntent(e.labPatch(e.change))
	start := e.head()
	a := e.reviewed()
	e.refused(a, "candidate/proven_changed", start)
	eq(t, "requests", e.prov.count(), 0)
	if _, err := os.Stat(filepath.Join(e.root, provenPatchName)); err != nil {
		t.Fatalf("patch file removed on refusal: %v", err)
	}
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
			e.provenIntent(e.labPatch(e.change), "This change repairs setup: the commit adds the line.")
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
	e.provenIntent(e.labPatch(e.change))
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
	e.provenIntent(e.labPatch(e.change))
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
	e.provenIntent(e.labPatch(e.change))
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

func TestAProvenPatchLandsAsOneCommitWithNoBuilderAndNoBranch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		prep     func(e *env) string
		provided bool
	}{
		{"untracked git diff", func(e *env) string { return e.labPatch(e.change) }, false},
		{"provided git diff", func(e *env) string { return e.labPatch(e.change) }, true},
		{"untracked git format-patch", func(e *env) string { return e.labFormatPatch(e.change) }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			tree := tc.prep(e)
			if tc.provided {
				e.markProvided(provenPatchName)
			}
			e.provenIntent(tree)
			branchesBefore := e.gitOut("branch", "--list")
			f := e.prov
			f.then(submit(f, "approve"))
			start := e.head()
			a := e.reviewed()
			if a.exit != 0 || a.err != nil {
				t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
			}
			eq(t, "requests", f.count(), len(f.reviewRequests()))
			eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
			eq(t, "branches", e.gitOut("branch", "--list"), branchesBefore)
			eq(t, "message", e.gitOut("log", "-1", "--format=%B"), "Preserve the fixture\n\nKogen-Intent: fixture")
			eq(t, "app", e.read("app.txt"), "proven\n")
			eq(t, "binary", e.read("public/og.png"), provenBinary)
			if files := e.gitOut("ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(files, provenPatchName) {
				t.Fatalf("patch file was committed in HEAD:\n%s", files)
			}
			if _, err := os.Stat(filepath.Join(e.root, provenPatchName)); !os.IsNotExist(err) {
				t.Fatalf("patch file still in checkout after landing: %v", err)
			}
			eq(t, "status", e.gitOut("status", "--porcelain"), "?? .kogen/intents/")
			contains(t, "stdout", a.out.String(), "  build model: none, proven patch "+provenPatchName)
		})
	}
}

func TestAProvenPatchRefusalsLeaveCheckoutAndPatchIntact(t *testing.T) {
	t.Parallel()
	wrongTree := strings.Repeat("0", 40)
	cases := []struct {
		name      string
		prep      func(e *env) string
		keepPatch bool
		check     func(t *testing.T, out, tree string)
	}{
		{"wrong tree", func(e *env) string {
			tree := e.labPatch(e.change)
			e.provenIntent(wrongTree)
			return tree
		}, true, func(t *testing.T, out, tree string) {
			contains(t, "output", out, "candidate/proven_tree")
			contains(t, "output", out, tree)
			contains(t, "output", out, wrongTree)
		}},
		{"does not apply", func(e *env) string {
			tree := e.labPatch(e.change)
			e.write("app.txt", "diverged\n")
			e.run("git", "commit", "-qam", "diverge")
			e.provenIntent(tree)
			return tree
		}, true, func(t *testing.T, out, _ string) {
			contains(t, "output", out, "does not apply")
		}},
		{"branch name missing file", func(e *env) string {
			e.provenIntentFor("lab/change", wrongTree)
			return ""
		}, false, func(t *testing.T, out, _ string) {
			contains(t, "output", out, "intent/proven_patch")
			contains(t, "output", out, "lab/change")
			contains(t, "output", out, "patch file")
		}},
		{"missing file", func(e *env) string {
			e.provenIntentFor("missing.patch", wrongTree)
			return ""
		}, false, func(t *testing.T, out, _ string) {
			contains(t, "output", out, "intent/proven_patch")
			contains(t, "output", out, "missing.patch")
			contains(t, "output", out, "patch file")
		}},
		{"malformed", func(e *env) string {
			e.provenIntent("nothing")
			return ""
		}, false, func(t *testing.T, out, _ string) {
			contains(t, "output", out, "intent/proven_commit: the kogen-commit block must hold one line")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			tree := c.prep(e)
			start := e.head()
			trackedBefore := e.gitOut("diff")
			a := e.reviewed()
			if a.exit == 0 {
				t.Fatalf("landed: %s", a.shown())
			}
			c.check(t, a.shown(), tree)
			eq(t, "head", e.head(), start)
			eq(t, "tracked diff", e.gitOut("diff"), trackedBefore)
			if c.keepPatch {
				if _, err := os.Stat(filepath.Join(e.root, provenPatchName)); err != nil {
					t.Fatalf("patch file missing after refusal: %v", err)
				}
			}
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
	e.provenIntent(e.labPatch(e.change))
	start := e.head()
	a := e.reviewed()
	e.refused(a, "candidate/proven_red", start)
	eq(t, "requests", e.prov.count(), 0)
	if _, err := os.Stat(filepath.Join(e.root, provenPatchName)); err != nil {
		t.Fatalf("patch file removed on refusal: %v", err)
	}
}

func TestReviewRefusesABlockingFaultInAProvenCommit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.provenIntent(e.labPatch(e.change))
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
	if _, err := os.Stat(filepath.Join(e.root, provenPatchName)); err != nil {
		t.Fatalf("patch file removed on refusal: %v", err)
	}
}

func TestAReviewRepairCannotChangeAProvenCommit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.provenIntent(e.labPatch(e.change))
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
	tree := e.labPatch(e.change)
	e.write(project.IntentMDPath(testSlug), "# Preserve the fixture\n\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nApply the change.\n\n"+
		"```kogen-commit\n"+provenPatchName+" "+tree+"\n```\n")
	e.approve()
	start := e.head()
	a := e.reviewed()
	e.refused(a, "no scenario", start)
}
