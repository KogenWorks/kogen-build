package build

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// approveSecond writes and approves a second Intent whose own files (its folder and its steps
// file) are new to the checkout, as every item's are on a lane that builds item after item.
func approveSecond(t *testing.T, e *env) {
	t.Helper()
	const slug, steps = "second", "features/steps/second__steps.js"
	e.write(project.IntentMDPath(slug), `# Another fixture

Slug: second
Model: not applicable — no model for this fixture

Acceptance:
- `+project.FeaturePath(slug)+`
- `+steps+`

## Tests
- the fixture stays as it is: the acceptance scenario (existing)

## Source comparison
- addressed: preserve app.txt fixture behavior; source request; contract Tests and acceptance.feature.

## Feasibility
- none
`)
	e.write(project.FeaturePath(slug), testFeature)
	e.write(steps, "// steps\n")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := project.Baseline(e.root, slug, cfg)
	if err != nil {
		t.Fatal(err)
	}
	err = project.WriteApproval(e.root, project.Approval{Slug: slug, SHA256: project.Hash(e.root, baseline), Base: e.head(),
		Approver: "Kogen Integration <kogen-integration@example.invalid>", ApprovedAt: "2026-10-22T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
}

// The next item's start tree is the previous item's landed tree plus the next Intent's own
// files, so its baseline asks the host ledger about a tree no Build verified. A check that does
// not read those files is answered by the record of the tree without them; the check that names
// Kogen's folder is not; and the gate pass, which is on the real tree, still runs.
func TestBaselineReusesThePreviousBuildsTreeBesideTheNextIntentsFiles(t *testing.T) {
	t.Parallel()
	unit := project.Check{Name: "unit", Run: `echo unit >> "$KBO_LOG"`}
	reads := project.Check{Name: "reads", Run: `echo reads >> "$KBO_LOG"; : .kogen/intents`}
	// The shared acceptance script reports the first Intent's feature only; this one reports the
	// feature of whichever Intent the checkout holds.
	dir := physical(t, t.TempDir())
	report := filepath.Join(dir, "second.ndjson")
	text, err := reportText(project.FeaturePath("second"), testFeature, "PASSED")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, report, text, 0o644)
	accept := filepath.Join(dir, "accept.sh")
	writeFile(t, accept, "#!/bin/sh\nif [ -f "+project.FeaturePath("second")+" ]; then cp '"+report+"' \"$KOGEN_ACCEPTANCE_REPORT\"\n"+
		"else cp '"+filepath.Join(filepath.Dir(sharedAccept), "green.ndjson")+"' \"$KOGEN_ACCEPTANCE_REPORT\"; fi\n", 0o755)
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{unit, reads}
		c.Acceptance.Run = accept
	})
	log := filepath.Join(physical(t, t.TempDir()), "executions.log")
	e.extraEnv = []string{"KBO_LOG=" + log}
	e.approve()
	e.prov.then(prose("done"))
	if a := e.build(); a.exit != 0 {
		t.Fatalf("Build A exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "executions after Build A", executionsOf(t, log), []string{"unit", "reads"})
	landedTree := e.gitOut("rev-parse", "HEAD^{tree}")

	approveSecond(t, e)
	e.prov.then(prose("done"))
	before := e.runIDs()
	if a := e.build(func(in *Input) { in.Slug = "second" }); a.exit != 0 {
		t.Fatalf("Build B exit %d\n%s", a.exit, a.shown())
	}
	var b string
	for _, id := range e.runIDs() {
		if !slices.Contains(before, id) {
			b = id
		}
	}
	if b == "" {
		t.Fatal("no new run")
	}
	var baseline []string
	for _, ev := range reuseEvents(t, e, b) {
		if ev["tree"] == landedTree {
			baseline = append(baseline, ev["name"].(string))
		}
	}
	eq(t, "checks Build B's baseline took from Build A's tree", baseline, []string{"unit"})
	got := executionsOf(t, log)[2:]
	slices.Sort(got)
	eq(t, "executions in Build B", got, []string{"reads", "unit"})
}

// What the loop sets differently for each attempt does not change a check's environment; what
// a check can see does.
func TestCheckEnvironmentIgnoresPerAttemptVariables(t *testing.T) {
	t.Parallel()
	tools := physical(t, t.TempDir())
	check := project.Check{Name: "gate", Run: "true"}
	environment := func(env ...string) string {
		a := checkAttempt(t, append([]string{"PATH=" + tools}, env...), check)
		return checkEnvironment(toolchainIdentity(a.commandEnv()), check)
	}
	base := environment("A=1", "KOGEN_ATTEMPT_ID=one", "SSH_AUTH_SOCK=/tmp/one", "KL_RUN=one")
	eq(t, "other per-attempt values", environment("A=1", "KOGEN_ATTEMPT_ID=two", "SSH_AUTH_SOCK=/tmp/two", "KL_RUN=two"), base)
	eq(t, "no per-attempt variables", environment("A=1"), base)
	if environment("A=2", "KOGEN_ATTEMPT_ID=one") == base {
		t.Error("a session variable did not change the environment")
	}
}
