package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func requireCandidateEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "ready", Run: "grep -q candidate app.txt"}}
	})
	files := map[string]string{
		".kogen/intents/other/intent.md":          "# Other\n",
		".kogen/intents/other/acceptance.feature": "Feature: other\n",
		"features/steps/other__steps.js":          "// other steps\n",
		"features/steps/other__driver/main.go":    "package main\n",
	}
	var add []string
	for p, c := range files {
		e.write(p, c)
		add = append(add, p)
	}
	e.run("git", append([]string{"add"}, add...)...)
	e.run("git", "commit", "-q", "-m", "historical Intent")
	e.approve()
	return e
}

func TestRefusesEarlierIntentWritesAtOnceAndContinues(t *testing.T) {
	cases := []struct {
		name      string
		tool      string
		args      map[string]any
		file      string
		wantText  string
		setupLink bool
	}{
		{
			name:     "write_file step file",
			tool:     "write_file",
			args:     map[string]any{"path": "features/steps/other__steps.js", "content": "edited\n"},
			file:     "features/steps/other__steps.js",
			wantText: "// other steps\n",
		},
		{
			name:     "write_file step driver",
			tool:     "write_file",
			args:     map[string]any{"path": "features/steps/other__driver/main.go", "content": "package main\nfunc main() {}\n"},
			file:     "features/steps/other__driver/main.go",
			wantText: "package main\n",
		},
		{
			name:     "replace_text intent file",
			tool:     "replace_text",
			args:     map[string]any{"path": ".kogen/intents/other/acceptance.feature", "old_text": "other", "new_text": "edited"},
			file:     ".kogen/intents/other/acceptance.feature",
			wantText: "Feature: other\n",
		},
		{
			name:      "write_file via symlink",
			tool:      "write_file",
			args:      map[string]any{"path": "alias.js", "content": "edited\n"},
			file:      "features/steps/other__steps.js",
			wantText:  "// other steps\n",
			setupLink: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := requireCandidateEnv(t)
			if tc.setupLink {
				if err := os.Symlink("features/steps/other__steps.js", filepath.Join(e.root, "alias.js")); err != nil {
					t.Fatal(err)
				}
				e.run("git", "add", "alias.js")
				e.run("git", "commit", "-q", "-m", "symlink to historical step file")
				e.approve()
			}
			start := e.head()
			e.prov.then(
				e.prov.calls(tc.tool, tc.args),
				e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}),
			)
			a := e.build()
			if a.exit != 0 || a.err != nil {
				t.Fatalf("got exit %d err %v, want 0\n%s\n%s", a.exit, a.err, a.out, a.errs)
			}
			if e.head() == start {
				t.Fatal("got no commit, want Build to continue and commit")
			}
			gotBytes, err := os.ReadFile(filepath.Join(e.root, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if string(gotBytes) != tc.wantText {
				t.Fatalf("got file content %q, want %q", string(gotBytes), tc.wantText)
			}
			output := strings.Join(e.prov.toolOutputs(), "\n")
			if !strings.Contains(output, "refused:") || !strings.Contains(output, "other") {
				t.Fatalf("got tool outputs %q (reqs=%d), want refusal naming owner %q\nout:\n%s\nerrs:\n%s", output, e.prov.count(), "other", a.out.String(), a.errs.String())
			}
		})
	}
}

func TestAllowedEarlierIntentWriteSucceeds(t *testing.T) {
	const p = ".kogen/intents/other/acceptance.feature"
	e := requireCandidateEnv(t)
	e.write(".kogen/intents/other/intent.md", "# Other\n\nSlug: other\nModel: not applicable — test\nAcceptance:\n- "+p+"\n\nOther.\n")
	e.run("git", "commit", "-qam", "valid historical Intent")
	e.allowProtected(project.ProtectedEdit{Path: p, Reason: "update the scenario"})
	start := e.head()
	e.prov.then(
		e.prov.calls("write_file", map[string]any{"path": p, "content": "Feature: edited\n"}),
		e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}),
		submit(e.prov, "approve"),
	)
	r := e.reviewed()
	if r.exit != 0 || e.head() == start {
		t.Fatalf("got exit %d %s, want verified reviewed commit", r.exit, r.shown())
	}
	eq(t, "earlier Intent unchanged", e.run("git", "show", "HEAD:"+p), "Feature: other\n")
	output := strings.Join(e.prov.toolOutputs(), "\n")
	if !strings.Contains(output, "refused:") || !strings.Contains(output, "other") {
		t.Fatalf("got tool outputs %q, want refusal naming owner %q", output, "other")
	}
}

func TestRetiredEarlierIntentEditIsRefusedAtOnce(t *testing.T) {
	const p = "features/steps/other__steps.js"
	e := requireCandidateEnv(t)
	md := project.IntentMDPath(testSlug)
	e.write(md, strings.Replace(e.read(md), "## Tests", "This change retires "+p+".\n\n## Tests", 1))
	e.approve()
	start := e.head()
	e.prov.then(
		e.prov.calls("write_file", map[string]any{"path": p, "content": "edited\n"}),
		e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}),
	)
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("got exit %d err %v, want 0\n%s\n%s", a.exit, a.err, a.out, a.errs)
	}
	if e.head() == start {
		t.Fatal("got no commit, want Build to continue and commit")
	}
	gotBytes, err := os.ReadFile(filepath.Join(e.root, p))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != "// other steps\n" {
		t.Fatalf("got file content %q, want %q", string(gotBytes), "// other steps\n")
	}
	output := strings.Join(e.prov.toolOutputs(), "\n")
	if !strings.Contains(output, "refused:") || !strings.Contains(output, "other") {
		t.Fatalf("got tool outputs %q, want refusal naming owner %q", output, "other")
	}
}

func TestBuilderInstructionsWarnAboutEarlierIntents(t *testing.T) {
	instructions := promptFile("goal-builder")
	if !strings.Contains(instructions, "earlier Intents") || !strings.Contains(instructions, "cannot be changed") {
		t.Fatalf("got goal-builder instructions without earlier Intent rule:\n%s", instructions)
	}
}
