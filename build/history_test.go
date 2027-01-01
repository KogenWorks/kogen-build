package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// historyCandidateEnv commits another Intent's folder and its step files, then configures one check
// that appends a line to the returned marker file only on a tree that holds the candidate's
// app.txt: the baseline run on the unchanged tree writes nothing.
func historyCandidateEnv(t *testing.T) (*env, string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "check-marker")
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "marker", Run: "if grep -q candidate app.txt; then printf 'check\\n' >> '" + marker + "'; fi"}}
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
	return e, marker
}

func historyCandidateRefusal(t *testing.T, a *attempt, want ...string) {
	t.Helper()
	shown := a.shown()
	if a.exit != 1 || !strings.Contains(shown, "candidate/history_changed: the Build changed approved historical files: ") {
		t.Fatalf("exit %d err %v, want the candidate/history_changed refusal with exit 1\n%s\n%s", a.exit, a.err, shown, a.errs)
	}
	for _, p := range want {
		if !strings.Contains(shown, p) {
			t.Fatalf("the history_changed refusal does not name %q:\n%s", p, shown)
		}
	}
}

func historyCandidateNoCheckRan(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the check command ran before the history refusal: marker %s stat error %v", marker, err)
	}
}

func TestHistoryEditInAnotherIntentFolderIsRefusedBeforeChecks(t *testing.T) {
	e, marker := historyCandidateEnv(t)
	start := e.head()
	e.prov.then(e.prov.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		"shell", map[string]any{"command": "printf 'Feature: edited\\n' > .kogen/intents/other/acceptance.feature"}))
	a := e.build()
	historyCandidateRefusal(t, a, ".kogen/intents/other/acceptance.feature")
	historyCandidateNoCheckRan(t, marker)
	if e.head() != start {
		t.Fatal("a commit was made")
	}
}

func TestHistoryEditOfAnotherIntentsStepDriverIsRefusedBeforeReplay(t *testing.T) {
	e, marker := historyCandidateEnv(t)
	start := e.head()
	e.prov.then(e.prov.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		"shell", map[string]any{"command": "printf 'package main\\n\\nfunc main() {}\\n' > features/steps/other__driver/main.go"}))
	a := e.build()
	historyCandidateRefusal(t, a, "features/steps/other__driver/main.go")
	historyCandidateNoCheckRan(t, marker)
	if _, err := os.Stat(filepath.Join(e.root, ".kogen/local/replay")); !os.IsNotExist(err) {
		t.Fatalf("replay evidence exists: %v", err)
	}
	err := filepath.WalkDir(filepath.Join(e.root, ".kogen/local/runs"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(strings.ToLower(d.Name()), "replay") {
			t.Errorf("the run directory records replay output: %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if e.head() != start {
		t.Fatal("a commit was made")
	}
}

func TestHistoryDeletionIsRefusedBeforeChecks(t *testing.T) {
	e, marker := historyCandidateEnv(t)
	start := e.head()
	e.prov.then(e.prov.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		"shell", map[string]any{"command": "rm features/steps/other__steps.js"}))
	a := e.build()
	historyCandidateRefusal(t, a, "features/steps/other__steps.js")
	historyCandidateNoCheckRan(t, marker)
	if e.head() != start {
		t.Fatal("a commit was made")
	}
}

func TestHistoryAdditionsPassTheEarlyCheck(t *testing.T) {
	e, marker := historyCandidateEnv(t)
	start := e.head()
	e.prov.then(e.prov.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		"shell", map[string]any{"command": "printf 'own notes\\n' > .kogen/intents/fixture/notes.md"},
		"write_file", map[string]any{"path": "features/steps/fixture__extra.js", "content": "// new step file\n"}))
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s\n%s", a.exit, a.err, a.out, a.errs)
	}
	b, err := os.ReadFile(marker)
	if err != nil || string(b) != "check\n" {
		t.Fatalf("marker = %q, %v; want the check to have run once", b, err)
	}
	if !strings.Contains(a.out.String(), "  review: approved") {
		t.Fatalf("the Build did not proceed to review:\n%s", a.out)
	}
	if e.head() == start {
		t.Fatal("no commit was made")
	}
}

func TestAllowedHistoryEdit(t *testing.T) {
	const p = ".kogen/intents/other/acceptance.feature"
	for _, tc := range []struct {
		name, command, refusal string
	}{
		{"edit", "printf 'Feature: edited\\n' > " + p, "history_changed"},
		{"symlink", "rm " + p + "; ln -s ../../../app.txt " + p, "baseline_changed"},
		{"deletion", "rm " + p, "history_changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := historyCandidateEnv(t)
			e.write(".kogen/intents/other/intent.md", "# Other\n\nSlug: other\nModel: not applicable — test\nAcceptance:\n- "+p+"\n\nOther.\n")
			e.run("git", "commit", "-qam", "valid historical Intent")
			e.allowProtected(project.ProtectedEdit{Path: p, Reason: "update the scenario"})
			start := e.head()
			f := e.prov
			f.then(f.calls("shell", map[string]any{"command": tc.command}), submit(f, "approve"))
			var out Outcome
			r := e.reviewed(func(in *Input) { in.Outcome = &out })
			if tc.refusal != "" {
				if r.exit != 1 || e.head() != start || len(f.reviewRequests()) != 0 || !strings.Contains(r.shown(), "candidate/"+tc.refusal) {
					t.Fatalf("got %d %s want candidate/%s before review without commit", r.exit, r.shown(), tc.refusal)
				}
				return
			}
			if r.exit != 0 || e.head() == start || len(f.reviewRequests()) == 0 || len(out.Checks) == 0 {
				t.Fatalf("got %d %s want verified reviewed commit", r.exit, r.shown())
			}
			eq(t, "verified tree", e.gitOut("rev-parse", "HEAD^{tree}"), strippedTree(t, e, out.Tree))
			eq(t, "allowed edit", e.run("git", "show", "HEAD:"+p), "Feature: edited\n")
			eq(t, "retained steps", e.run("git", "show", "HEAD:features/steps/other__steps.js"), "// other steps\n")
		})
	}
}
