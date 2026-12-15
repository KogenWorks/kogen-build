package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// A green check outlives its Build: a later Build on the same host, checkout, tree, command and
// environment reuses it in its baseline and its passes, and a tree that differs runs it.
func TestGreenCheckIsReusedAcrossBuilds(t *testing.T) {
	t.Parallel()
	unit := project.Check{Name: "unit", Run: `echo unit >> "$KBO_LOG"`}
	e, log := reuseEnv(t, unit)
	landed := func() string {
		t.Helper()
		e.approve()
		e.prov.then(prose("done"))
		before := e.runIDs()
		a := e.build()
		if a.exit != 0 {
			t.Fatalf("exit %d\n%s", a.exit, a.shown())
		}
		for _, id := range e.runIDs() {
			found := false
			for _, old := range before {
				found = found || old == id
			}
			if !found {
				if o := e.result(id)["outcome"]; o != "landed" && o != "already_present" {
					t.Fatalf("outcome %v", o)
				}
				return id
			}
		}
		t.Fatal("no new run")
		return ""
	}
	landed()
	eq(t, "executions after Build A", executionsOf(t, log), []string{"unit"})

	// The baseline receipts are another mechanism; without them only the host ledger can answer.
	if err := os.Remove(filepath.Join(e.root, ".git", reuseReceiptFile)); err != nil {
		t.Fatal(err)
	}
	b := landed()
	eq(t, "executions after Build B", executionsOf(t, log), []string{"unit"})
	if got := len(reuseEvents(t, e, b)); got < 2 {
		t.Fatalf("Build B reuse events: %d, want its baseline and pass 1 reused", got)
	}

	writeFile(t, filepath.Join(e.root, "other.txt"), "one more file\n", 0o644)
	e.run("git", "add", "other.txt")
	e.run("git", "commit", "-qm", "one more file")
	landed()
	eq(t, "executions after Build C", executionsOf(t, log), []string{"unit", "unit"})
}
