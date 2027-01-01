package build

import (
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/tools"
)

func TestHistoryEditLineSingleWriteRefusal(t *testing.T) {
	e, _ := historyCandidateEnv(t)
	p := ".kogen/intents/other/acceptance.feature"
	a := &Attempt{
		State: State{
			Root:  e.root,
			Slug:  testSlug,
			Start: e.head(),
		},
		repo: git.New(e.root, nil),
	}
	call := tools.Call{
		Name:      "write_file",
		Arguments: `{"path":"` + p + `","content":"Feature: edited\n"}`,
		Item: map[string]any{
			"type":      "function_call",
			"call_id":   "c1",
			"name":      "write_file",
			"arguments": `{"path":"` + p + `","content":"Feature: edited\n"}`,
		},
	}
	msg, err := a.refuseHistoricalWrite(call)
	if err != nil {
		t.Fatalf("refuseHistoricalWrite error: %v", err)
	}
	wantLine := "This change edits protected file " + p + ": <reason>."
	if !strings.Contains(msg, wantLine) {
		t.Fatalf("got refusal %q, want line %q", msg, wantLine)
	}
	if !strings.Contains(msg, "retirement") {
		t.Fatalf("got refusal %q, want retirement named", msg)
	}
}

func TestHistoryEditLineTwoRefusedFiles(t *testing.T) {
	first := "features/steps/other__steps.js"
	second := "features/steps/third__steps.js"
	e, _ := historyCandidateEnv(t)
	e.write(".kogen/intents/third/intent.md", "# Third\n\nSlug: third\nModel: not applicable — test\nAcceptance:\n- "+second+"\n\nThird.\n")
	e.write(second, "// third steps\n")
	e.run("git", "add", "-A")
	e.run("git", "commit", "-qm", "add third Intent")
	e.approve()
	e.prov.then(e.prov.calls("shell", map[string]any{"command": "echo changed >> " + first + "; echo changed >> " + second}))
	a := e.build()
	if a.exit != 1 {
		t.Fatalf("got exit %d, want 1\n%s", a.exit, a.shown())
	}
	shown := a.shown()
	for _, p := range []string{first, second} {
		wantLine := "This change edits protected file " + p + ": <reason>."
		if strings.Count(shown, wantLine) != 1 {
			t.Fatalf("got %d occurrences of %q in:\n%s", strings.Count(shown, wantLine), wantLine, shown)
		}
	}
	if !strings.Contains(shown, "retirement") {
		t.Fatalf("got refusal without retirement named:\n%s", shown)
	}
}

func TestHistoryEditLineAllowsDeclaredStepEdits(t *testing.T) {
	first := "features/steps/other__steps.js"
	second := "features/steps/third__steps.js"
	e, _ := historyCandidateEnv(t)
	e.write(".kogen/intents/other/intent.md", "# Other\n\nSlug: other\nModel: not applicable — test\nAcceptance:\n- .kogen/intents/other/acceptance.feature\n- "+first+"\n\nOther.\n")
	e.write(".kogen/intents/third/intent.md", "# Third\n\nSlug: third\nModel: not applicable — test\nAcceptance:\n- "+second+"\n\nThird.\n")
	e.write(second, "// third steps\n")
	e.run("git", "add", "-A")
	e.run("git", "commit", "-qm", "add historical Intents")
	e.allowProtected(
		project.ProtectedEdit{Path: first, Reason: "update first step"},
		project.ProtectedEdit{Path: second, Reason: "update second step"},
	)
	start := e.head()
	e.prov.then(
		e.prov.calls("write_file", map[string]any{"path": first, "content": "// edited first\n"}),
		e.prov.calls("write_file", map[string]any{"path": second, "content": "// edited second\n"}),
		submit(e.prov, "approve"),
	)
	r := e.reviewed()
	if r.exit != 0 || e.head() == start {
		t.Fatalf("got exit %d %s, want verified reviewed commit", r.exit, r.shown())
	}
	eq(t, "first step edited", e.run("git", "show", "HEAD:"+first), "// edited first\n")
	eq(t, "second step edited", e.run("git", "show", "HEAD:"+second), "// edited second\n")
}
