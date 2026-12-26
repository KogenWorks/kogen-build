package build

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/loop"
)

func TestRequestIntentMarker(t *testing.T) {
	const marked = "# t\n\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\ndo it\n"
	if !requestIntent(marked) {
		t.Error("a request Intent is not recognised")
	}
	if requestIntent("# t\n\nAcceptance:\n- a\n\n## Request\n\ndo it\n") {
		t.Error("an Intent that only has a Request heading is taken as a request Intent")
	}
}

func TestBuilderBriefFenceHandlesBackticksInIntent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	intentText := "# Update helper\n\nSlug: " + testSlug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\n```go\nfunc helper() {}\n```\n\nKeep behavior unchanged.\n"
	e.write(project.IntentMDPath(testSlug), intentText)
	if err := os.Remove(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
		t.Fatal(err)
	}
	e.run("git", "add", "-A")
	e.run("git", "commit", "-qm", "request intent")
	b := &Attempt{
		State:  State{Root: e.root, Slug: testSlug, IntentText: intentText, Config: &project.Config{}},
		intent: &project.Intent{Slug: testSlug, Title: "Update helper", Text: intentText},
	}
	brief, err := b.brief()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief.Stable, "````markdown\n") {
		t.Fatalf("brief did not widen fence past embedded backticks:\n%s", brief.Stable)
	}
	fence := ""
	outside := map[string]bool{}
	for _, line := range strings.Split(brief.Stable, "\n") {
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, "`") == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") {
			n := len(line) - len(strings.TrimLeft(line, "`"))
			fence = line[:n]
			continue
		}
		outside[line] = true
	}
	for _, heading := range []string{"# Configured commands", "# Protected paths (never edit)", "# Working rules"} {
		if !outside[heading] {
			t.Errorf("heading %q was swallowed inside an open code fence", heading)
		}
	}
}

const plainRequest = "# Update app\n\nSlug: " + testSlug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nWrite candidate to app.txt.\n"

func attemptFor(t *testing.T, intentText string) *Attempt {
	t.Helper()
	e := newEnv(t)
	e.write(project.IntentMDPath(testSlug), intentText)
	if requestIntent(intentText) {
		if err := os.Remove(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
			t.Fatal(err)
		}
	}
	e.write("README.md", "project readme\n")
	e.run("git", "add", "-A")
	e.run("git", "commit", "-qm", "intent")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := project.LoadIntent(e.root, testSlug)
	if err != nil {
		t.Fatal(err)
	}
	return &Attempt{
		State:  State{Root: e.root, Slug: testSlug, IntentText: intent.Text, Config: cfg},
		intent: intent,
		repo:   git.New(e.root, nil),
	}
}

func goalOf(t *testing.T, b *Attempt) (executor.Brief, string) {
	t.Helper()
	brief, err := b.brief()
	if err != nil {
		t.Fatal(err)
	}
	g, err := b.goalLoop(loop.Round{}, b.Config.Models["build"], loop.Hooks{}, func() []any { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return brief, g.Intent
}

func TestRequestIntentGetsTheShortBrief(t *testing.T) {
	t.Parallel()
	brief, goal := goalOf(t, attemptFor(t, plainRequest))
	if !brief.Lean {
		t.Error("a request Intent is not lean")
	}
	for _, gone := range []string{"project readme", "# Testing rules", "# Files", "# Acceptance feature"} {
		if strings.Contains(brief.Stable+brief.Dynamic, gone) {
			t.Errorf("request brief carries %q", gone)
		}
	}
	for _, want := range []string{"# Intent: Update app", "# Configured commands", "# Protected paths (never edit)", "# Working rules"} {
		if !strings.Contains(goal, want) {
			t.Errorf("GoalLoop.Intent lacks %q", want)
		}
	}
}

func TestModelIntentKeepsTheWholeBrief(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b := attemptFor(t, e.read(project.IntentMDPath(testSlug)))
	brief, goal := goalOf(t, b)
	if brief.Lean {
		t.Error("a model-written Intent is lean")
	}
	for _, want := range []string{"# Acceptance feature", "# Project instructions (README.md)\n\nproject readme", "# Testing rules (docs/testing-rules.md)",
		"# Changing existing code and tests", protectedIntro, manifestNotice} {
		if !strings.Contains(brief.Stable, want) {
			t.Errorf("brief of a model Intent lost %q", want)
		}
	}
	if !strings.Contains(brief.Dynamic, "# Files\n\n") || goal != brief.Dynamic {
		t.Errorf("dynamic %q goal %q", brief.Dynamic, goal)
	}
}

func TestRequestIntentIgnoresQuotedDesignReference(t *testing.T) {
	t.Parallel()
	const text = "# Document screen\n\n" +
		"Slug: doc-screen\n" +
		"Model: not applicable — the request is the whole contract\n" +
		"Acceptance:\n\n" +
		"## Request\n\n" +
		"```kogen-design-reference\n" +
		`[{"file":"screen.png","sha256":"0123456789abcdef","governs":"Whole view","capture":"screen.png"}]` + "\n" +
		"```\n"
	if got := designReferences(text); len(got) != 0 {
		t.Errorf("designReferences on request Intent = %+v, want empty", got)
	}
	if got := screenReferences(text); len(got) != 0 {
		t.Errorf("screenReferences on request Intent = %+v, want empty", got)
	}
}

func TestRequestIntentBuildWritesValidPackageFacts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	intentText := "# Update app\n\nSlug: " + testSlug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Feasibility\n\n- none\n\n## Source comparison\n\n- addressed: request.\n\n## Request\n\nWrite candidate to app.txt.\n"
	e.write(project.IntentMDPath(testSlug), intentText)
	if err := os.Remove(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
		t.Fatal(err)
	}
	e.run("git", "add", "-A")
	e.run("git", "commit", "-qm", "request intent")
	e.approve()
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
	if a := e.build(); a.exit != 0 || a.err != nil {
		t.Fatalf("build: exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(e.read(".kogen/local/packages/"+testSlug+".json")), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["package_state"] != "valid" {
		t.Fatalf("package_state = %v, want valid", doc["package_state"])
	}
}
