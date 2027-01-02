package build

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/loop"
	"github.com/KogenAI/kogen-review/review"
)

func TestRequestIntentMarker(t *testing.T) {
	t.Parallel()
	const reqIntent = "# Update app\n\nSlug: req\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nDo the work.\n\n## One-time proofs\n- quoted: `exit 42`\n"
	const stdWithRequest = "# Update app\n\nSlug: req\nModel: not applicable — standard\nAcceptance:\n\n## Request\n\nDo the work.\n"
	const markerAfterH2 = "# Update app\n\nSlug: req\nAcceptance:\n\n## Request\n\nModel: not applicable — the request is the whole contract\n"
	const markerWithoutRequest = "# Update app\n\nSlug: req\nModel: not applicable — the request is the whole contract\nAcceptance:\n"

	cases := []struct {
		name string
		text string
		want bool
	}{
		{"marked request intent", reqIntent, true},
		{"standard intent with Request heading", stdWithRequest, false},
		{"marker after h2 heading", markerAfterH2, false},
		{"marker without Request heading", markerWithoutRequest, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := review.IsRequestIntent(tc.text); got != tc.want {
				t.Errorf("IsRequestIntent() = %v, want %v", got, tc.want)
			}
		})
	}

	root := t.TempDir()
	intent, err := project.ReadIntent(root, "req", map[string][]byte{project.IntentMDPath("req"): []byte(reqIntent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := missingAcceptance(root, "req", intent); err != nil {
		t.Errorf("missingAcceptance(request intent) = %v, want nil", err)
	}
	if proofs := oneTimeProofs(reqIntent); proofs != nil {
		t.Errorf("oneTimeProofs(request intent) = %v, want nil", proofs)
	}
	st := &State{Root: root, Slug: "req", IntentText: reqIntent}
	if st.pureRemoval() {
		t.Errorf("pureRemoval(request intent) = true, want false")
	}
	if !st.scenariolessRequest() {
		t.Errorf("scenariolessRequest(request intent) = false, want true")
	}
	scenarios, ok := expectedScenarios(st)
	if ok || len(scenarios) != 0 {
		t.Errorf("expectedScenarios(request intent) = (%v, %v), want (nil, false)", scenarios, ok)
	}

	nonEmptyAcc := strings.Replace(reqIntent, "Acceptance:\n", "Acceptance:\n- features/steps/other.js\n", 1)
	intentNonEmpty, err := project.ReadIntent(root, "req", map[string][]byte{project.IntentMDPath("req"): []byte(nonEmptyAcc)})
	if err != nil {
		t.Fatal(err)
	}
	if err := missingAcceptance(root, "req", intentNonEmpty); err == nil {
		t.Errorf("missingAcceptance(request intent with non-empty Acceptance) = nil, want error")
	}
}

func TestBuilderBriefFenceHandlesBackticksInIntent(t *testing.T) {
	t.Parallel()
	fenceCases := []struct {
		name string
		text string
		want string
	}{
		{"no backticks", "plain text", "```"},
		{"inline backticks", "use `go test`", "```"},
		{"double backticks", "use ``code``", "```"},
		{"triple backticks", "```go\nfunc f() {}\n```", "````"},
		{"quadruple backticks", "````markdown\nhi\n````", "`````"},
	}
	for _, tc := range fenceCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := markdownFence(tc.text); got != tc.want {
				t.Errorf("markdownFence() = %q, want %q", got, tc.want)
			}
		})
	}

	root := t.TempDir()
	slug := "fenced"
	intentText := "# Fenced\n\nSlug: " + slug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\n```go\nfunc helper() {}\n```\n"
	intent, err := project.ReadIntent(root, slug, map[string][]byte{project.IntentMDPath(slug): []byte(intentText)})
	if err != nil {
		t.Fatal(err)
	}
	b := &Attempt{
		State: State{
			Root:       root,
			Slug:       slug,
			Config:     &project.Config{Checks: []project.Check{{Name: "unit", Run: "go test ./..."}}},
			IntentText: intentText,
			Baseline:   []string{project.IntentMDPath(slug), project.ConfigPath},
		},
		intent: intent,
	}
	brief, err := b.brief()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief.Stable, "````markdown\n"+intentText+"````\n\n") {
		t.Fatalf("brief did not wrap Intent in 4-backtick fence:\n%s", brief.Stable)
	}
	for _, heading := range []string{"# Configured commands", "# Protected paths (never edit)", "# Working rules"} {
		if !strings.Contains(brief.Stable, "\n"+heading+"\n") {
			t.Errorf("brief missing heading %q", heading)
		}
	}
}

func TestRequestIntentGetsTheShortBrief(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	slug := "req-brief"
	intentText := "# Short brief\n\nSlug: " + slug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nImplement the change.\n"
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Project\nreadme-only-marker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".kogen/local/knowledge"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".kogen/local/knowledge/build.md"), []byte("build-knowledge-marker\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, project.IntentDir(slug)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, project.ModelPath(slug)), []byte("module m {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	intent, err := project.ReadIntent(root, slug, map[string][]byte{project.IntentMDPath(slug): []byte(intentText)})
	if err != nil {
		t.Fatal(err)
	}
	b := &Attempt{
		State: State{
			Root:       root,
			Slug:       slug,
			Config:     &project.Config{Checks: []project.Check{{Name: "gate", Run: "true"}}},
			IntentText: intentText,
			Baseline:   []string{project.IntentMDPath(slug), project.ConfigPath},
		},
		intent: intent,
	}
	brief, err := b.brief()
	if err != nil {
		t.Fatal(err)
	}
	if brief.Dynamic != "" {
		t.Errorf("brief.Dynamic = %q, want empty", brief.Dynamic)
	}
	blocks := openingBlocks(brief.Stable, brief.Dynamic)
	if len(blocks) != 1 {
		t.Fatalf("len(openingBlocks) = %d, want 1", len(blocks))
	}
	for _, want := range []string{
		"# Intent: Short brief",
		"build-knowledge-marker",
		"# model.qnt",
		"# Configured commands",
		"gate: true",
		"# Protected paths (never edit)",
		"# Working rules",
		silencingNotice,
		sharedSupportNotice,
		historicalFilesNotice,
	} {
		if !strings.Contains(brief.Stable, want) {
			t.Errorf("lean brief missing %q", want)
		}
	}
	for _, forbidden := range []string{
		"readme-only-marker",
		"# Project instructions (README.md)",
		"# Testing rules",
		"Source provenance:",
		"# Acceptance feature",
		"# Files",
	} {
		if strings.Contains(brief.Stable, forbidden) {
			t.Errorf("lean brief unexpectedly contains %q", forbidden)
		}
	}
	g, err := b.goalLoop(loop.Round{}, project.Role{}, loop.Hooks{}, func() []any { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if g.Intent != brief.Stable {
		t.Errorf("GoalLoop.Intent did not carry the full lean brief")
	}
}

func TestModelIntentGetsTheShortBriefWithItsFeature(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	slug := testSlug
	intentText := "# Standard with Request\n\nSlug: " + slug + "\nModel: not applicable — standard intent\nAcceptance:\n- " + project.FeaturePath(slug) + "\n- " + stepsFile + "\n\n## Request\n\nKeep the whole brief.\n"
	intent, err := project.ReadIntent(e.root, slug, map[string][]byte{project.IntentMDPath(slug): []byte(intentText)})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	b := &Attempt{
		State: State{
			Root:       e.root,
			Slug:       slug,
			Config:     cfg,
			IntentText: intentText,
			Baseline:   []string{project.IntentMDPath(slug), project.FeaturePath(slug), stepsFile, project.ConfigPath},
		},
		repo:   e.gitRepo(),
		intent: intent,
	}
	brief, err := b.brief()
	if err != nil {
		t.Fatal(err)
	}
	blocks := openingBlocks(brief.Stable, brief.Dynamic)
	if len(blocks) != 1 {
		t.Fatalf("len(openingBlocks) = %d, want 1", len(blocks))
	}
	for _, want := range []string{
		"# Acceptance feature (" + project.FeaturePath(slug) + ")",
		"acceptance: ",
		"# Protected paths (never edit)",
		changeRule,
	} {
		if !strings.Contains(brief.Stable, want) {
			t.Errorf("brief missing %q", want)
		}
	}
	for _, forbidden := range []string{
		"Source provenance:",
		"# Project instructions (README.md)",
		"# Testing rules",
		"# Changing existing code and tests",
		"# Files",
	} {
		if strings.Contains(brief.Stable, forbidden) {
			t.Errorf("brief unexpectedly contains %q", forbidden)
		}
	}
	g, err := b.goalLoop(loop.Round{}, project.Role{}, loop.Hooks{}, func() []any { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if g.Intent != brief.Stable {
		t.Errorf("GoalLoop.Intent did not carry the full brief")
	}
}

func TestRequestIntentIgnoresQuotedDesignReference(t *testing.T) {
	t.Parallel()
	const refBlock = "```kogen-design-reference\n[{\"file\":\"screen.png\",\"sha256\":\"0123456789abcdef\",\"governs\":\"Whole view\",\"capture\":\"screen.png\"}]\n```\n"
	reqText := "# Request\n\nSlug: req\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nQuoted block:\n\n" + refBlock
	stdText := "# Standard\n\nSlug: std\nModel: not applicable — standard\nAcceptance:\n- .kogen/intents/std/acceptance.feature\n\n" + refBlock

	if got := designReferences(reqText); got != nil {
		t.Errorf("designReferences(request intent) = %v, want nil", got)
	}
	if got := screenReferences(reqText); len(got) != 0 {
		t.Errorf("screenReferences(request intent) = %v, want empty", got)
	}
	if got := designReferences(stdText); len(got) != 1 || got[0].File != "screen.png" || got[0].Capture != "screen.png" {
		t.Errorf("designReferences(standard intent) = %v, want 1 reference", got)
	}
}

func TestRequestIntentBuildWritesValidPackageFacts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := os.Remove(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
		t.Fatal(err)
	}
	intentText := "# Update app\n\nSlug: " + testSlug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nWrite candidate to app.txt.\n\n```go\nfunc helper() {}\n```\n\n```kogen-design-reference\n[{\"file\":\"screen.png\",\"sha256\":\"0123456789abcdef\",\"governs\":\"Whole view\",\"capture\":\"screen.png\"}]\n```\n\n## One-time proofs\n- quoted proof: `exit 42`\n"
	e.write(project.IntentMDPath(testSlug), intentText)
	e.write("scripts/screen", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(e.root, "scripts/screen"), 0o755); err != nil {
		t.Fatal(err)
	}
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
	eq(t, "committed", e.gitOut("show", "HEAD:app.txt"), "candidate")

	raw, err := os.ReadFile(filepath.Join(e.root, ".kogen/local/packages", testSlug+".json"))
	if err != nil {
		t.Fatalf("read package facts: %v", err)
	}
	var pkg map[string]any
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatalf("decode package facts: %v", err)
	}
	eq(t, "package_state", pkg["package_state"], any("valid"))

	reqs := e.prov.requests()
	if len(reqs) == 0 {
		t.Fatalf("expected at least 1 builder request")
	}
	input := requestInput(reqs[0])
	blocks := input[0].(map[string]any)["content"].([]any)
	if len(blocks) != 1 {
		t.Fatalf("len(opening blocks) = %d, want 1", len(blocks))
	}
	body := blocks[0].(map[string]any)["text"].(string)
	for _, want := range []string{"````markdown\n", "# Scenarios and model to write", "# Configured commands", "gate: test -f app.txt", "# Protected paths (never edit)", "# Working rules"} {
		contains(t, "opening brief", body, want)
	}
	for _, forbidden := range []string{"# Project instructions (README.md)", "# Testing rules", "Source provenance:", "# Acceptance feature", "# Files", "scripts/screen"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("opening brief unexpectedly contains %q", forbidden)
		}
	}
}
