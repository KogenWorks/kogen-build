package build

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// affectedChecks is one check whose whole command always passes and whose affected command needs the
// builder's edit, so the log shows which of the two a pass ran.
func affectedChecks() []project.Check {
	return []project.Check{{
		Name:     "unit",
		Run:      `echo full >> "$KBO_LOG"`,
		Affected: `echo affected >> "$KBO_LOG"; grep -qx fixed app.txt`,
	}}
}

func TestAffectedChecksRunBeforeTheWholeGateOfABuilderRound(t *testing.T) {
	t.Parallel()
	write := func(e *env, content string) handler {
		return e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": content})
	}
	t.Run("a red affected pass skips the whole gate and goes back to the builder", func(t *testing.T) {
		t.Parallel()
		e, log := reuseEnv(t, affectedChecks()...)
		e.prov.then(write(e, "half\n"), write(e, "fixed\n"))
		e.build()
		id := e.onlyRun()
		eq(t, "outcome", e.result(id)["outcome"], any("landed"))
		// The baseline runs the whole command, each builder turn runs the whole command, and the affected command stops
		// round 1 and passes in round 2, which then runs the whole gate.
		eq(t, "executions", executionsOf(t, log), []string{"full", "full", "affected", "full", "affected"})
		reqs := e.prov.requests()
		if len(reqs) < 2 {
			t.Fatalf("requests %d", len(reqs))
		}
		input, _ := json.Marshal(requestInput(reqs[1]))
		if !strings.Contains(string(input), "stage-affected-1") {
			t.Fatalf("the builder's second request does not carry the affected failure: %s", input)
		}
		affected := eventsNamed(e.events(id), "affected_pass")
		if len(affected) != 2 || affected[0]["green"] != false || affected[1]["green"] != true {
			t.Fatalf("affected_pass events: %v", affected)
		}
		_, state := e.checkpoint(id)
		pass := state["last_pass"].(map[string]any)
		eq(t, "last pass is the whole gate", pass["green"], any(true))
		if repairs, _ := state["repairs"].(float64); repairs != 1 {
			t.Fatalf("repairs %v, want 1 (the red affected pass)", state["repairs"])
		}
	})
	t.Run("a green affected pass is followed by the whole gate", func(t *testing.T) {
		t.Parallel()
		e, log := reuseEnv(t, affectedChecks()...)
		e.prov.then(write(e, "fixed\n"))
		e.build()
		id := e.onlyRun()
		eq(t, "outcome", e.result(id)["outcome"], any("landed"))
		eq(t, "executions", executionsOf(t, log), []string{"full", "full", "affected"})
		affected := eventsNamed(e.events(id), "affected_pass")
		if len(affected) != 1 || affected[0]["green"] != true {
			t.Fatalf("affected_pass events: %v", affected)
		}
	})
	t.Run("a round that changed configuration runs the whole gate only", func(t *testing.T) {
		t.Parallel()
		e, log := reuseEnv(t, affectedChecks()...)
		e.prov.then(e.prov.calls(
			"write_file", map[string]any{"path": "app.txt", "content": "fixed\n"},
			"write_file", map[string]any{"path": "config/app.yml", "content": "a: 1\n"}))
		e.build()
		id := e.onlyRun()
		eq(t, "outcome", e.result(id)["outcome"], any("landed"))
		eq(t, "executions", executionsOf(t, log), []string{"full", "full"})
		eq(t, "affected events", len(eventsNamed(e.events(id), "affected_pass")), 0)
	})
	t.Run("checks without affected commands run as before", func(t *testing.T) {
		t.Parallel()
		e, log := reuseEnv(t, project.Check{Name: "unit", Run: `echo full >> "$KBO_LOG"`})
		e.prov.then(write(e, "fixed\n"))
		e.build()
		id := e.onlyRun()
		eq(t, "outcome", e.result(id)["outcome"], any("landed"))
		eq(t, "executions", executionsOf(t, log), []string{"full", "full"})
		eq(t, "affected events", len(eventsNamed(e.events(id), "affected_pass")), 0)
	})
}

func TestAffectedChecksAreLeftToDeclaredStages(t *testing.T) {
	t.Parallel()
	b := &Attempt{}
	b.Config = &project.Config{Checks: affectedChecks()}
	b.StagePlan = []stageDef{{ID: "one", Checks: []string{"true"}}}
	_, feedback, red, err := b.affectedFirst(context.Background())
	if err != nil || red || feedback != "" {
		t.Fatalf("a Build with declared stages ran affected checks: red %v feedback %q err %v", red, feedback, err)
	}
}

func TestFullGatePath(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]bool{
		".kogen/project.yaml": true, "config/runtime.exs": true, "mix.lock": true, "Gemfile.lock": true,
		"go.mod": true, "go.sum": true, "sub/go.mod": true, "package-lock.json": true, "web/yarn.lock": true,
		"pnpm-lock.yaml": true, "Cargo.lock": true, "priv/repo/migrations/1_a.exs": true,
		"db/migrations/2_b.sql": true, "app/migrations/x.py": true,
		"lib/app.ex": false, "app.txt": false, "internal/config/x.go": false, "docs/locking.md": false,
		"migrations.md": false, "go.mod.txt": false,
	} {
		if got := fullGatePath(p); got != want {
			t.Errorf("fullGatePath(%q) = %v, want %v", p, got, want)
		}
	}
}
