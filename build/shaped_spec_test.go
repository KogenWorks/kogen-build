package build

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	namedModel   = "spec/quint/named.qnt"
	namedFeature = "spec/features/named.feature"
)

type protectedRecorder struct {
	approveWithoutReview
	seen *[]string
}

func (r protectedRecorder) Review(ctx context.Context, b *Attempt, pass verify.Pass) (Approved, error) {
	*r.seen = slices.Clone(b.reviewSubject(pass).Candidate.Protected)
	return r.approveWithoutReview.Review(ctx, b, pass)
}

func (e *env) readinessRecord() string {
	return filepath.Join(e.root, ".kogen/local/readiness", testSlug+".json")
}

func (e *env) approveShapedSpecs() {
	e.t.Helper()
	e.write(namedModel, "module named { val Before = true }\n")
	e.run("git", "add", namedModel)
	e.run("git", "commit", "-qm", "fixture model")
	e.write(namedModel, "module named { val After = true }\n")
	e.write(namedFeature, "Feature: Named\n")
	e.write(project.IntentMDPath(testSlug), e.read(project.IntentMDPath(testSlug))+"\n## Specification\n\n`"+namedModel+"` and `"+namedFeature+"`\n")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		e.t.Fatal(err)
	}
	intent, _, err := project.CheckIntent(e.root, testSlug, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	baseline, err := project.Baseline(e.root, testSlug, cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	repo := e.gitRepo()
	tree, err := repo.Tree(e.head(), nil)
	if err != nil {
		e.t.Fatal(err)
	}
	readiness := &verify.Readiness{Root: e.root, Repo: repo, Config: cfg}
	if err := readiness.RecordPass(sessionOf(e), testSlug, &verify.Ready{Intent: intent, Model: intent.Model,
		Baseline: baseline, SHA256: project.Hash(e.root, baseline), Head: e.head(), CandidateTree: tree}); err != nil {
		e.t.Fatal(err)
	}
	e.approve()
}

func (e *env) modelTools() verify.Tools {
	e.t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		e.t.Fatal(err)
	}
	quint := filepath.Join(e.aux, "quint.js")
	writeFile(e.t, quint, "", 0o644)
	return verify.Tools{Node: node, Quint: quint}
}

func (e *env) committedSince(start string) []string {
	return strings.Fields(e.gitOut("diff", "--name-only", start, "HEAD"))
}

func TestBuildCommitsAndProtectsShapedSpecFiles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.approveShapedSpecs()
	e.prov.then(landScript(e.prov)...)
	start := e.head()
	var protected []string
	tools := e.modelTools()
	a := e.build(func(in *Input) { in.Deps.Tools, in.Reviewer = tools, protectedRecorder{seen: &protected} })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	committed := e.committedSince(start)
	for _, p := range []string{namedModel, namedFeature} {
		if !slices.Contains(committed, p) {
			t.Fatalf("got committed %v, want %s in it", committed, p)
		}
		if !slices.Contains(protected, p) {
			t.Fatalf("got protected %v, want %s in it", protected, p)
		}
	}
	eq(t, "model", e.gitOut("show", "HEAD:"+namedModel), "module named { val After = true }")
}

func TestBuildRefusesShapedSpecFilesThatNeedANewApproval(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		after func(e *env)
		file  string
	}{
		{"edited", func(e *env) { e.write(namedFeature, "Feature: Edited\n") }, namedFeature},
		{"removed", func(e *env) {
			if err := os.Remove(filepath.Join(e.root, namedFeature)); err != nil {
				e.t.Fatal(err)
			}
		}, namedFeature},
		{"put back", func(e *env) { e.write(namedModel, "module named { val Before = true }\n") }, namedModel},
		{"record renewed", func(e *env) {
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(e.readinessRecord(), later, later); err != nil {
				e.t.Fatal(err)
			}
		}, namedModel},
		{"record missing", func(e *env) {
			if err := os.Remove(e.readinessRecord()); err != nil {
				e.t.Fatal(err)
			}
		}, namedModel},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.approveShapedSpecs()
			c.after(e)
			a := e.build()
			eq(t, "exit", a.exit, 1)
			contains(t, "output", a.shown(), "intent/changed_since_approval: ")
			contains(t, "output", a.shown(), c.file)
			contains(t, "output", a.shown(), "kogen intent approve "+testSlug)
			if len(e.runIDs()) != 0 || e.prov.count() != 0 {
				t.Fatalf("got runs %v and %d requests, want none", e.runIDs(), e.prov.count())
			}
		})
	}
}

func TestABuildStartedWithShapedSpecFilesResumes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.approveShapedSpecs()
	start := e.head()
	tools := e.modelTools()
	opened := make(chan struct{})
	e.prov.then(hang(opened))
	stopped, done := e.start(func(in *Input) { in.Deps.Tools = tools })
	select {
	case <-opened:
	case <-done:
		t.Fatalf("got exit %d before the hanging request\n%s", stopped.exit, stopped.shown())
	}
	stopped.s.Interrupt("SIGINT")
	<-done
	eq(t, "interrupted exit", stopped.exit, 130)
	e.prov.then(landScript(e.prov)...)
	a := e.resume(e.onlyRun(), func(in *ResumeInput) { in.Deps.Tools = tools })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	committed := e.committedSince(start)
	for _, p := range []string{namedModel, namedFeature} {
		if !slices.Contains(committed, p) {
			t.Fatalf("got committed %v, want %s in it", committed, p)
		}
	}
}
