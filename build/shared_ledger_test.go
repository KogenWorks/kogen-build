package build

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestBaselineReusesShapeHostCheckLedgerAndRespectsOffFlag(t *testing.T) {
	t.Parallel()
	unit := project.Check{Name: "unit", Run: `echo unit >> "$KBO_LOG"; ! grep -qx BAD app.txt`}
	e, log := reuseEnv(t, unit)
	e.extraEnv = append(e.extraEnv, "NO_COLOR=1")
	e.approve()

	sShape, _, _ := e.session()
	sShape.Env = append(append([]string(nil), sShape.Env...), "KOGEN_SHAPE_REQUEST_INTENT=1")
	repo := git.New(e.root, sShape.Env)
	tree, err := snapshotTree(repo, e.head(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := e.deps().Tools
	envHash := verify.CheckEnvironment(verify.ToolchainIdentity(verify.CommandEnv(sShape, tools)), unit)
	snap := verify.NewReuseSnapshot(sShape, tools, tree, e.root).Key(unit.Run)
	verify.HostCheckLedgerWrite(e.home, e.root, verify.CheckLedgerRecord{
		Name:        unit.Name,
		Command:     unit.Run,
		Tree:        tree,
		Environment: envHash,
		Output:      "from-shape\n",
		Snapshot:    snap,
	})
	path := verify.HostCheckLedgerPath(e.home, e.root, verify.CheckKey(unit.Name, unit.Run, tree, envHash))
	if !strings.Contains(path, filepath.Join(".cache", "kogen", "check-ledger")) {
		t.Fatalf("unexpected shared ledger path: %s", path)
	}

	sBuild, _, _ := e.session()
	run1, err := StartRun(e.root)
	if err != nil {
		t.Fatal(err)
	}
	a1 := &Attempt{
		State: State{Root: e.root, Start: e.head(), Run: run1, Config: &project.Config{Checks: []project.Check{unit}}},
		s:     sBuild,
		deps:  e.deps(),
		repo:  repo,
	}
	if err := a1.recordBaseline(context.Background()); err != nil {
		t.Fatal(err)
	}
	eq(t, "executions after reused baseline", executionsOf(t, log), []string{})
	if len(reuseEvents(t, e, run1.ID)) != 1 {
		t.Fatalf("expected 1 check_reuse event, got %v", reuseEvents(t, e, run1.ID))
	}

	sOff := sys.NewWith(append(append([]string(nil), sBuild.Env...), "KOGEN_BASELINE_REUSE=off"), e.root)
	run2, err := StartRun(e.root)
	if err != nil {
		t.Fatal(err)
	}
	a2 := &Attempt{
		State: State{Root: e.root, Start: e.head(), Run: run2, Config: &project.Config{Checks: []project.Check{unit}}},
		s:     sOff,
		deps:  e.deps(),
		repo:  repo,
	}
	if err := a2.recordBaseline(context.Background()); err != nil {
		t.Fatal(err)
	}
	eq(t, "executions with KOGEN_BASELINE_REUSE=off", executionsOf(t, log), []string{"unit"})
	if len(reuseEvents(t, e, run2.ID)) != 0 {
		t.Fatalf("KOGEN_BASELINE_REUSE=off reused host ledger: %v", reuseEvents(t, e, run2.ID))
	}

	if err := os.WriteFile(filepath.Join(e.root, "app.txt"), []byte("BAD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run3, err := StartRun(e.root)
	if err != nil {
		t.Fatal(err)
	}
	a3 := &Attempt{
		State: State{Root: e.root, Start: e.head(), Run: run3, Config: &project.Config{Checks: []project.Check{unit}}},
		s:     sBuild,
		deps:  e.deps(),
		repo:  repo,
	}
	if err := a3.recordBaseline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a3.CheckBaseline) != 1 || a3.CheckBaseline[0].Status == 0 {
		t.Fatalf("planted fault missed by baseline: %+v", a3.CheckBaseline)
	}
}
