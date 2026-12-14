package build

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-verification/verify"
)

// namedFeedbackSteps is an acceptance helper of the kind the feedback is about: it requires a
// named Go test to have run exactly once and pass, and asserts without the test's own name.
const namedFeedbackSteps = `const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const { Then } = require('@cucumber/cucumber');

Then('the required test {string} runs exactly once and passes in {string}', function (name, pkg) {
  const r = spawnSync('go', ['test', '-json', '-count=1', pkg, '-run', '^' + name + '$'], { encoding: 'utf8', cwd: process.cwd() });
  const rows = (r.stdout || '').split('\n').filter(s => s.startsWith('{')).map(s => JSON.parse(s));
  const runs = rows.filter(x => x.Test === name && x.Action === 'run').length;
  const ends = rows.filter(x => x.Test === name && x.Action === 'pass').length;
  assert.ok(runs === 1 && ends === 1, 'a required test did not run\n' + r.stdout);
});
`

const namedFeedbackFeature = `Feature: Named tests
  Scenario: The widget behaves
    Then the required test "TestWidgetBehaves" runs exactly once and passes in "./widget"
`

// realBuildTools are the repository's own Node and Cucumber, else the Cucumber the environment
// names in KOGEN_CUCUMBER (as the configured acceptance command runs it; a copy of the tree has
// no node_modules of its own), or a skip when neither is installed.
func realBuildTools(t *testing.T) verify.Tools {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not available")
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..")
	tools := verify.Tools{Node: node, Cucumber: filepath.Join(root, "testdata/tools/cucumber/node_modules")}
	if _, err := os.Stat(filepath.Join(tools.Cucumber, "@cucumber/cucumber/bin/cucumber.js")); err != nil {
		tools.Cucumber = os.Getenv("KOGEN_CUCUMBER")
		if _, err := os.Stat(filepath.Join(tools.Cucumber, "@cucumber/cucumber/bin/cucumber.js")); tools.Cucumber == "" || err != nil {
			t.Skip("run npm ci in testdata/tools/cucumber for the real Cucumber")
		}
	}
	return tools
}

func goCache(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		t.Skip("go is not available")
	}
	return strings.TrimSpace(string(out))
}

// namedFeedbackEnv is a project whose acceptance is the real Cucumber over namedFeedbackFeature
// and namedFeedbackSteps, in a Go module.
func namedFeedbackEnv(t *testing.T) (*env, verify.Tools) {
	t.Helper()
	tools := realBuildTools(t)
	cache := goCache(t)
	e := newEnv(t, func(c *project.Config) {
		c.Acceptance = &project.Acceptance{
			Run: `GOCACHE=` + cache + ` GOTOOLCHAIN=local GOWORK=off NODE_PATH="$KOGEN_CUCUMBER" "$KOGEN_NODE" "$KOGEN_CUCUMBER/@cucumber/cucumber/bin/cucumber.js" ` +
				`--strict --require 'features/steps/*.js' --format "message:$KOGEN_ACCEPTANCE_REPORT" "$KOGEN_ACCEPTANCE_FEATURES"`,
			StepsDir: "features/steps",
		}
	})
	e.write("go.mod", "module nfwidget\n\ngo 1.21\n")
	e.write("widget/widget.go", "package widget\n\nfunc Name() string { return \"widget\" }\n")
	e.run("git", "add", "go.mod", "widget/widget.go")
	e.run("git", "commit", "-qm", "go module")
	e.write(project.FeaturePath(testSlug), namedFeedbackFeature)
	e.write(stepsFile, namedFeedbackSteps)
	e.approve()
	return e, tools
}

func TestNamedFeedbackBuilderRepair(t *testing.T) {
	t.Parallel()
	e, tools := namedFeedbackEnv(t)
	wrong := "package widget\n\nimport \"testing\"\n\nfunc TestWidgetBehaviour(t *testing.T) {\n\tif Name() != \"widget\" {\n\t\tt.Fatal(Name())\n\t}\n}\n"
	missing := regexp.MustCompile(`\n\s+(Test\w+): did not run`)
	e.prov.then(
		e.prov.calls("write_file", map[string]any{"path": "widget/widget_test.go", "content": wrong}, "finish", map[string]any{"summary": "first"}),
		// The correction is chosen from the feedback the first round received.
		func(w http.ResponseWriter, r *http.Request) {
			reqs := e.prov.requests()
			var feedback string
			for _, o := range toolOutputsOf(reqs[len(reqs)-1]) {
				if strings.HasPrefix(o, "Verification pass 1 is not green.") {
					feedback = o
				}
			}
			m := missing.FindStringSubmatch(feedback)
			if m == nil {
				t.Errorf("the feedback names no missing test:\n%s", feedback)
				refused()(w, r)
				return
			}
			fixed := strings.Replace(wrong, "TestWidgetBehaviour", m[1], 1)
			e.prov.calls("write_file", map[string]any{"path": "widget/widget_test.go", "content": fixed}, "finish", map[string]any{"summary": "second"})(w, r)
		},
	)
	a := e.build(func(in *Input) { in.Deps.Tools = tools })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	res := e.result(e.onlyRun())
	eq(t, "passes", res["passes"], any(float64(2)))
	eq(t, "repairs", res["repairs"], any(float64(1)))
	var feedback string
	for _, o := range e.prov.toolOutputs() {
		if strings.HasPrefix(o, "Verification pass 1 is not green.") {
			feedback = o
		}
	}
	for _, part := range []string{
		"required tests that did not run",
		"TestWidgetBehaves: did not run (no tests to run)",
		"acceptance ran them in: ./widget; package nfwidget/widget",
		"step definition: " + stepsFile + " line 5",
	} {
		contains(t, "feedback", feedback, part)
	}
	if got := e.read("widget/widget_test.go"); !strings.Contains(got, "func TestWidgetBehaves(") {
		t.Fatalf("the repaired test:\n%s", got)
	}
	eq(t, "landed test", strings.Contains(e.gitOut("show", "HEAD:widget/widget_test.go"), "TestWidgetBehaves"), true)
}

func toolOutputsOf(req map[string]any) []string {
	var out []string
	items, _ := req["input"].([]any)
	for _, it := range items {
		if m, _ := it.(map[string]any); m["type"] == "function_call_output" {
			out = append(out, m["output"].(string))
		}
	}
	return out
}

// compatCapture is the first rendered request of a passing Build, reduced to what Kogen owns
// (kogenOwnedRequest), and the feedback of a red pass with an ordinary assertion failure, with
// this run's paths and cache identity replaced. The passing Build's repository tracks
// .kogen/models.yaml (trackLineup), so every coordinator lists it in the baseline and the request
// names it among the project's files; the red Build's repository does not.
func compatCapture(t *testing.T) (map[string]any, string) {
	t.Helper()
	pass := newEnv(t)
	pass.trackLineup()
	pass.prov.then(landScript(pass.prov)...)
	if a := pass.build(); a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	red := newEnv(t)
	red.prov.then(
		red.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}, "finish", map[string]any{"summary": "first"}),
		red.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}, "finish", map[string]any{"summary": "second"}),
	)
	if a := red.build(); a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "red build passes", red.result(red.onlyRun())["passes"], any(float64(2)))
	var feedback string
	for _, o := range red.prov.toolOutputs() {
		if strings.HasPrefix(o, "Verification pass 1 is not green.") {
			feedback = o
		}
	}
	req := pass.prov.requests()[0]
	delete(req, "prompt_cache_key")
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	text := kogenOwnedRequest(t, strings.NewReplacer(pass.aux, "<aux>", pass.root, "<root>").Replace(string(raw)))
	var normalized map[string]any
	if err := json.Unmarshal([]byte(text), &normalized); err != nil {
		t.Fatal(err)
	}
	return normalized, strings.ReplaceAll(feedback, red.aux, "<aux>")
}

// TestNamedFeedbackCompatibility compares the ordinary assertion feedback and the first request
// of a passing Build with testdata/named-feedback-compat.json, which holds what they were before
// named-test feedback existed. It is a frozen golden that must not change without deliberate
// intent; `go test ./... -update` rewrites it from the current output (a Git diff to review like
// any other change).
func TestNamedFeedbackCompatibility(t *testing.T) {
	t.Parallel()
	// Ordinary assertion feedback and the requests of a passing Build are exactly what they
	// were before named-test feedback existed: testdata/named-feedback-compat.json holds them,
	// the request without the pinned loop's generic tool definitions and envelope fields.
	request, feedback := compatCapture(t)
	if *update {
		updateGoldenAfter(t, func() {
			updateGoldenJSON(t, "testdata/named-feedback-compat.json", indent1Golden, func(doc any) any {
				g := goldenObject(t, doc)
				g["feedback"], g["request"] = feedback, asJSONValue(t, request)
				return g
			})
		})
	} else {
		raw, err := os.ReadFile("testdata/named-feedback-compat.json")
		if err != nil {
			t.Fatal(err)
		}
		var want struct {
			Feedback string         `json:"feedback"`
			Request  map[string]any `json:"request"`
		}
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		want.Request["instructions"] = currentBuilderPrompt(want.Request["instructions"].(string))
		eq(t, "ordinary assertion feedback", feedback, want.Feedback)
		got, _ := json.Marshal(request)
		exp, _ := json.Marshal(want.Request)
		if string(got) != string(exp) {
			t.Fatalf("the passing Build's first request changed:\n got %s\nwant %s", got, exp)
		}
	}

	// Verdicts are unchanged: a wrongly named test keeps the pass red until the right one
	// exists, and only the red pass's feedback carries the names.
	e, tools := namedFeedbackEnv(t)
	test := func(name string) string {
		return "package widget\n\nimport \"testing\"\n\nfunc " + name + "(t *testing.T) {}\n"
	}
	e.prov.then(
		e.prov.calls("write_file", map[string]any{"path": "widget/widget_test.go", "content": test("TestElsewhere")}, "finish", map[string]any{"summary": "wrong name"}),
		e.prov.calls("write_file", map[string]any{"path": "widget/widget_test.go", "content": test("TestWidgetBehaves")}, "finish", map[string]any{"summary": "right"}),
	)
	a := e.build(func(in *Input) { in.Deps.Tools = tools })
	eq(t, "named-test build exit", a.exit, 0)
	res := e.result(e.onlyRun())
	eq(t, "named-test build passes", res["passes"], any(float64(2)))
	for _, o := range e.prov.toolOutputs() {
		if !strings.HasPrefix(o, "Verification pass 1 is not green.") {
			lacks(t, "a tool output", o, "required tests that did not run")
		}
	}
}

// TestWholeIntentRedFeedbackEndsWithTheFinishReminder: a red whole-Intent pass that goes back to
// the builder, native or external, ends with a blank line and the reminder; a scoped stage
// gate's red feedback does not.
func TestWholeIntentRedFeedbackEndsWithTheFinishReminder(t *testing.T) {
	t.Parallel()
	suffix := "\n\n" + finishReminder
	_, native := compatCapture(t)
	if !strings.HasSuffix(native, suffix) || strings.Count(native, finishReminder) != 1 {
		t.Fatalf("native feedback %q", native)
	}

	e := newEnv(t)
	e.useExecutor("")
	f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		if n == 2 {
			return externalWritesApp("candidate\n", executor.Usage{})(n, ctx, root, in)
		}
		return externalWritesApp("red\n", executor.Usage{})(n, ctx, root, in)
	})
	e.build(withExecutor(f, nil))
	seen := f.seen()
	if len(seen) < 2 || !strings.HasPrefix(seen[1].Feedback, "Verification pass 1 is not green.") || !strings.HasSuffix(seen[1].Feedback, suffix) || strings.Count(seen[1].Feedback, finishReminder) != 1 {
		t.Fatalf("external inputs %+v", seen)
	}

	st, _ := stagedEnv(t, []string{"echo scoped-failure; exit 1"})
	st.prov.then(st.prov.calls("write_file", map[string]any{"path": "unrelated.txt", "content": "1"}, "finish", map[string]any{"summary": "verify"}), refused())
	st.build()
	req := st.prov.requests()
	if len(req) < 2 {
		t.Fatalf("requests: %d", len(req))
	}
	if got := lastInput(req[1]); !strings.Contains(got, "Stage foundation failed; remain at this stage.") || strings.Contains(got, finishReminder) {
		t.Fatalf("stage feedback %q", got)
	}
}

// currentBuilderPrompt updates only the deliberately changed policy in frozen request fixtures.
func currentBuilderPrompt(s string) string {
	s = strings.ReplaceAll(s, "write_file, finish and report_blocker", "write_file, finish, report_blocker and cannot_edit")
	s = strings.ReplaceAll(s, "Plain blocked text does not stop the Build.", "If you cannot make a required edit (for example, a file is too large to rewrite safely or a tool prevents the edit), call cannot_edit with a concrete reason and affected paths so the Build stops immediately instead of repeating rounds. Plain blocked text does not stop the Build.")
	const old = "Kogen owns the complete acceptance/project gate at finish; avoid duplicating that whole gate in shell."
	const replacement = "Never run the project\x27s complete test suite or the whole gate, because Kogen runs it at finish; run only focused tests of the files being changed."
	const next = "- Implement exactly what the Intent asks."
	const edit = "- Change existing files with the write_file tool, not with shell commands such as sed, perl, tee or here-documents."
	const finish = "- When the implementation is complete, call finish."
	const keep = "- Keep behaviour the Intent does not name as changing: the output, diagnostics and error paths the current code already produces stay as they are, including on the code paths you rewrite. Before you finish, compare each rewritten path with the base version to confirm nothing the Intent left unmentioned was lost."
	if strings.Contains(s, `\n`+next) {
		s = strings.ReplaceAll(strings.ReplaceAll(s, old, replacement), next, edit+`\n`+next)
		return strings.ReplaceAll(s, finish, keep+`\n`+finish)
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, old, replacement), next, edit+"\n"+next)
	return strings.ReplaceAll(s, finish, keep+"\n"+finish)
}
