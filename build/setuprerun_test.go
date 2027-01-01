package build

import (
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestAStageGateWhoseSetupStillFailsAfterAnUneditedAnswerStops(t *testing.T) {
	t.Parallel()
	e, _ := stagedEnv(t, []string{"true"})
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Setup = []string{"if grep -qx candidate app.txt; then echo setup-broke; exit 7; fi"}
	e.writeConfig(cfg)
	e.run("git", "commit", "-qam", "failing setup")
	e.approve()
	e.prov.then(e.prov.calls(stageWrite(e.prov, "candidate")...))
	e.prov.then(sayings(4)...)
	a := e.build()
	eq(t, "exit", a.exit, 3)
	contains(t, "stdout", a.out.String(), "environment/setup_failed: Setup setup-1 failed (status=7).\n  setup-broke\n")
	eq(t, "requests", e.prov.count(), 2)
}
