package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestFeatureQuotesUnchangedBehaviour(t *testing.T) {
	t.Parallel()
	intent := "# Restructure\n\nSlug: r\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nSplit the helper into two files. Behaviour must stay as it is.\n"
	cases := []struct {
		name    string
		feature string
		want    bool
	}{
		{"quoted verbatim", "# \"Behaviour must stay as it is.\"\nFeature: r\n", true},
		{"colon form", "# restructuring: Behaviour must stay as it is.\nFeature: r\n", true},
		{"not in request", "# \"Behaviour must not change at all.\"\nFeature: r\n", false},
		{"in request but not unchanged statement", "# \"Split the helper into two files.\"\nFeature: r\n", false},
		{"no comment", "Feature: r\n", false},
		{"single quoted", "# 'Behaviour must stay as it is.'\nFeature: r\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := featureQuotesUnchangedBehaviour(tc.feature, intent)
			if got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFeatureExplainsNoModel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		feature string
		want    bool
	}{
		{"model none with reason", "# model: none — stateless change\nFeature: x\n", true},
		{"quint explanation", "# no quint model needed for a single flag\nFeature: x\n", true},
		{"bare word", "# model\nFeature: x\n", false},
		{"unrelated comment", "# scenario note\nFeature: x\n", false},
		{"no comment", "Feature: x\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := featureExplainsNoModel(tc.feature); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestInferModelSpec(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		modelText   string
		featureText string
		wantErr     bool
		wantInvs    []string
		wantSeed    string
		wantSamples string
		wantSteps   string
	}{
		{
			name:        "invariant comment with defaults",
			modelText:   "// invariant: nonNegative\nmodule m {}\n",
			wantInvs:    []string{"nonNegative"},
			wantSeed:    defaultModelSeed,
			wantSamples: defaultModelSamples,
			wantSteps:   defaultModelSteps,
		},
		{
			name:        "multiple invariants and custom bounds",
			modelText:   "// invariants: a, b\n// seed: 0x42\n// samples: 50\n// steps: 10\nmodule m {}\n",
			wantInvs:    []string{"a", "b"},
			wantSeed:    "0x42",
			wantSamples: "50",
			wantSteps:   "10",
		},
		{
			name:        "feature comment model spec",
			modelText:   "module m {}\n",
			featureText: "# model: .kogen/intents/s/model.qnt invariants=invA seed=7 samples=20 steps=10\nFeature: s\n",
			wantInvs:    []string{"invA"},
			wantSeed:    "7",
			wantSamples: "20",
			wantSteps:   "10",
		},
		{
			name:      "no invariant declared",
			modelText: "module m {}\n",
			wantErr:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := inferModelSpec("s", tc.modelText, tc.featureText)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if strings.Join(spec.Invariants, ",") != strings.Join(tc.wantInvs, ",") {
				t.Errorf("invariants = %v, want %v", spec.Invariants, tc.wantInvs)
			}
			if spec.Seed != tc.wantSeed || spec.Samples != tc.wantSamples || spec.Steps != tc.wantSteps {
				t.Errorf("bounds = (%s, %s, %s), want (%s, %s, %s)", spec.Seed, spec.Samples, spec.Steps, tc.wantSeed, tc.wantSamples, tc.wantSteps)
			}
		})
	}
}

func TestCheckNoScenarioNeverRecordsZeroPassed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	slug := "empty"
	if err := os.MkdirAll(filepath.Join(root, project.IntentDir(slug)), 0o755); err != nil {
		t.Fatal(err)
	}
	b := &Attempt{State: State{Root: root, Slug: slug}}
	pass := verify.Pass{
		Green:        true,
		Scenarioless: true,
		Acceptance:   &verify.Acceptance{Scenarios: []verify.ScenarioResult{}},
	}
	if !b.checkNoScenario(&pass) {
		t.Fatalf("checkNoScenario() = false, want true")
	}
	if pass.Green || pass.Scenarioless || pass.Acceptance != nil {
		t.Fatalf("pass = (green=%v scenarioless=%v acceptance=%v), want (false, false, nil)", pass.Green, pass.Scenarioless, pass.Acceptance)
	}
	if len(pass.Checks) != 1 || !strings.Contains(pass.Checks[0].Output, "no scenario") {
		t.Fatalf("checks = %+v, want failing check mentioning no scenario", pass.Checks)
	}
	if err := b.requireScenarios(verify.Pass{Scenarioless: true}); err == nil || !strings.Contains(err.Error(), "no scenario") {
		t.Fatalf("requireScenarios() = %v, want no scenario error", err)
	}
	se, ok := sys.AsError(noScenarioError(slug))
	if !ok || se.Reason != "no_scenario" {
		t.Fatalf("noScenarioError() = %+v, want no_scenario sys.Error", se)
	}
}

func TestRequestIntentLandsWithScenariosAndReportsBaseFailures(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := os.Remove(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
		t.Fatal(err)
	}
	intentText := "# Update app\n\nSlug: " + testSlug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\n1. app.txt contains candidate.\n"
	e.write(project.IntentMDPath(testSlug), intentText)
	feature := "# model: none — stateless file write\nFeature: Update app\n  Scenario: app.txt contains candidate\n    When I run the app\n    Then app.txt contains candidate\n"
	passReport := e.writeReportFile("pass.ndjson", project.FeaturePath(testSlug), feature, "PASSED")
	failReport := e.writeReportFile("fail.ndjson", project.FeaturePath(testSlug), feature, "FAILED")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Checks = []project.Check{{Name: "gate", Run: "test -f app.txt"}}
	cfg.Acceptance.Run = `if [ "$(cat app.txt)" = "candidate" ]; then cp ` + passReport + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 0; else cp ` + failReport + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 1; fi`
	e.write(".kogen/project.yaml", project.RenderConfig(cfg))
	e.gitOut("add", "-A")
	e.gitOut("commit", "-qm", "request intent fixture")
	e.approve()

	f := e.prov
	f.then(
		f.calls(writeAppWithLastingScenario()...),
		f.calls("write_file", map[string]any{"path": project.FeaturePath(testSlug), "content": feature}),
		f.calls("finish", map[string]any{"summary": "done"}),
		submit(f, "approve"),
	)
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("build failed: exit=%d err=%v\n%s", a.exit, a.err, a.shown())
	}
	headFiles := e.gitOut("ls-tree", "-r", "--name-only", "HEAD")
	contains(t, "HEAD", headFiles, "spec/features/app.feature")
	lacks(t, "HEAD", headFiles, project.FeaturePath(testSlug))
	lacks(t, "HEAD", headFiles, project.IntentMDPath(testSlug))
	eq(t, "feature on disk", strings.TrimSpace(e.read(project.FeaturePath(testSlug))), strings.TrimSpace(feature))
	eq(t, "intent unchanged on disk", strings.TrimSpace(e.read(project.IntentMDPath(testSlug))), strings.TrimSpace(intentText))
	contains(t, "output", a.shown(), "scenarios: 1 ran, all passed on the change, 1 failed on the starting code")
}

func TestRequestIntentRefusesAllPassingOnBaseThenRepairs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := os.Remove(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
		t.Fatal(err)
	}
	intentText := "# Update app\n\nSlug: " + testSlug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\n1. app.txt contains candidate.\n"
	e.write(project.IntentMDPath(testSlug), intentText)
	weakFeature := "# model: none — stateless file write\n# always-pass\nFeature: Update app\n  Scenario: app.txt contains candidate\n    When I run the app\n    Then app.txt contains candidate\n"
	goodFeature := "# model: none — stateless file write\nFeature: Update app\n  Scenario: app.txt contains candidate\n    When I run the app\n    Then app.txt contains candidate\n"
	weakPass := e.writeReportFile("weak-pass.ndjson", project.FeaturePath(testSlug), weakFeature, "PASSED")
	goodPass := e.writeReportFile("good-pass.ndjson", project.FeaturePath(testSlug), goodFeature, "PASSED")
	goodFail := e.writeReportFile("good-fail.ndjson", project.FeaturePath(testSlug), goodFeature, "FAILED")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Checks = []project.Check{{Name: "gate", Run: "test -f app.txt"}}
	cfg.Acceptance.Run = `if grep -q "always-pass" ` + project.FeaturePath(testSlug) + `; then cp ` + weakPass + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 0; fi; if [ "$(cat app.txt)" = "candidate" ]; then cp ` + goodPass + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 0; else cp ` + goodFail + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 1; fi`
	e.write(".kogen/project.yaml", project.RenderConfig(cfg))
	e.gitOut("add", "-A")
	e.gitOut("commit", "-qm", "request intent fixture")
	e.approve()

	f := e.prov
	f.then(
		f.calls(writeAppWithLastingScenario()...),
		f.calls("write_file", map[string]any{"path": project.FeaturePath(testSlug), "content": weakFeature}),
		f.calls("finish", map[string]any{"summary": "done"}),
		f.calls("write_file", map[string]any{"path": project.FeaturePath(testSlug), "content": goodFeature}),
		f.calls("finish", map[string]any{"summary": "repaired"}),
		submit(f, "approve"),
	)
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("build failed: exit=%d err=%v\n%s", a.exit, a.err, a.shown())
	}
	reqs := e.prov.requests()
	sawFeedback := false
	for _, r := range reqs {
		for _, item := range requestInput(r) {
			if m, ok := item.(map[string]any); ok {
				if out, ok := m["output"].(string); ok && strings.Contains(out, "already passed on the starting code") {
					sawFeedback = true
				}
			}
		}
	}
	if !sawFeedback {
		t.Fatalf("expected builder feedback explaining scenarios already passed on the starting code")
	}
	contains(t, "output", a.shown(), "scenarios: 1 ran, all passed on the change, 1 failed on the starting code")
}

func TestRequestIntentAllowsAllPassingWhenUnchangedQuoted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := os.Remove(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
		t.Fatal(err)
	}
	intentText := "# Restructure\n\nSlug: " + testSlug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nRestructure internals. Behaviour must stay as it is.\n"
	e.write(project.IntentMDPath(testSlug), intentText)
	feature := "# model: none — pure restructuring\n# \"Behaviour must stay as it is.\"\nFeature: Update app\n  Scenario: app.txt contains candidate\n    When I run the app\n    Then app.txt contains candidate\n"
	passReport := e.writeReportFile("pass.ndjson", project.FeaturePath(testSlug), feature, "PASSED")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Checks = []project.Check{{Name: "gate", Run: "test -f app.txt"}}
	cfg.Acceptance.Run = `cp ` + passReport + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 0`
	e.write(".kogen/project.yaml", project.RenderConfig(cfg))
	e.gitOut("add", "-A")
	e.gitOut("commit", "-qm", "request intent fixture")
	e.approve()

	f := e.prov
	f.then(
		f.calls(writeApp("candidate")...),
		f.calls("write_file", map[string]any{"path": project.FeaturePath(testSlug), "content": feature}),
		f.calls("finish", map[string]any{"summary": "done"}),
		submit(f, "approve"),
	)
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("build failed: exit=%d err=%v\n%s", a.exit, a.err, a.shown())
	}
	contains(t, "output", a.shown(), "scenarios: 1 ran, all passed on the change, 0 failed on the starting code (unchanged behaviour quoted)")
}

func writeAppWithLastingScenario() []any {
	return append(writeApp("candidate"), "write_file", map[string]any{"path": "spec/features/app.feature", "content": "Feature: App\n  Scenario: app.txt contains candidate\n    Then app.txt contains candidate\n"})
}

func (e *env) writeReportFile(name, feature, text, status string) string {
	e.t.Helper()
	p := filepath.Join(e.root, ".kogen", "local", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(reportFor(e.t, feature, text, status)), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}
