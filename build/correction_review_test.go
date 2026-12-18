package build

import (
	"context"
	"github.com/KogenAI/kogen-coordinator/project"
	"os"
	"path/filepath"
	"testing"
)

func TestCorrectionRefusesLandedBuild(t *testing.T) {
	e := newEnv(t)
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}), submit(f, "approve"))
	a := e.build()
	eq(t, "landed exit", a.exit, 0)
	id := e.onlyRun()
	e.credentials()
	in := ResumeInput{Deps: e.deps(), Project: e.root, ID: id}
	s, _, _ := e.session()
	p, err := in.PrepareCorrection(context.Background(), s)
	if err == nil || p.HeldReason == "" {
		t.Fatalf("landed build accepted: %+v %v", p, err)
	}
}

func TestCorrectionRunsChecksAgainForUnchangedTree(t *testing.T) {
	logs := physical(t, t.TempDir())
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "green", Run: "echo check >> " + shellQuote(filepath.Join(logs, "checks"))}, {Name: "red", Run: "test -f " + shellQuote(filepath.Join(logs, "ready"))}}
	})
	e.scopeIntent("red")
	e.approve()
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}))
	f.then(sayings(8)...)
	eq(t, "stop", e.build().exit, 1)
	id := e.onlyRun()
	eq(t, "outcome", e.result(id)["outcome"], any("no_progress"))
	e.credentials()
	in := ResumeInput{Deps: e.deps(), Project: e.root, ID: id}
	s, _, _ := e.session()
	p, err := in.PrepareCorrection(context.Background(), s)
	if err != nil || p.ChangedPaths == nil || len(p.ChangedPaths) != 0 {
		t.Fatalf("empty correction: %+v %v", p, err)
	}
	before, err := os.ReadFile(filepath.Join(logs, "checks"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logs, "ready"), []byte("yes"), 0600); err != nil {
		t.Fatal(err)
	}
	f.replace(submit(f, "approve"))
	code, err := in.ExecuteCorrection(context.Background(), s, p)
	if code != 0 || err != nil {
		t.Fatalf("red correction: %d %v", code, err)
	}
	after, err := os.ReadFile(filepath.Join(logs, "checks"))
	if err != nil {
		t.Fatal(err)
	}
	if len(after) <= len(before) {
		t.Fatal("green check was reused instead of rerun")
	}
}
