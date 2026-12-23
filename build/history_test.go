package build

import (
	"encoding/json"
	"fmt"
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
		"write_file", map[string]any{"path": ".kogen/intents/other/acceptance.feature", "content": "Feature: edited\n"}))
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
		"write_file", map[string]any{"path": "features/steps/other__driver/main.go", "content": "package main\n\nfunc main() {}\n"}))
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

func TestExactHistoryReplacement(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, command string
		land                         bool
	}{
		{"exact", "Feature: other\n", "Feature: edited\n", "", true},
		{"start byte drift", "Feature: different\n", "Feature: edited\n", "", false},
		{"changed mode", "Feature: other\n", "Feature: edited\n", "chmod +x .kogen/intents/other/acceptance.feature", false},
		{"symlink", "Feature: other\n", "Feature: edited\n", "rm .kogen/intents/other/acceptance.feature; ln -s ../../../../app.txt .kogen/intents/other/acceptance.feature", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := historyCandidateEnv(t)
			p := ".kogen/intents/other/acceptance.feature"
			cfg, err := project.LoadConfig(e.root)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Protect = []string{p}
			e.writeConfig(cfg)
			e.write("retired.txt", "retired\n")
			e.run("git", "add", "retired.txt")
			e.run("git", "commit", "-qam", "protect history")
			proposal, err := json.Marshal([]map[string]any{{"path": p, "before": []byte("Feature: other\n"), "after": []byte("Feature: edited\n")}})
			if err != nil {
				t.Fatal(err)
			}
			e.write(project.IntentDir(testSlug)+"/protected-changes.json", string(proposal))
			e.approve()
			a, err := project.ReadApproval(e.root, testSlug)
			if err != nil {
				t.Fatal(err)
			}
			a.ProtectedDiffSHA256 = sha(proposal)
			if err := project.WriteApproval(e.root, *a); err != nil {
				t.Fatal(err)
			}
			if tc.before != "Feature: other\n" {
				e.write(p, tc.before)
			}
			start := e.head()
			f := e.prov
			if tc.command == "" {
				f.then(f.calls("write_file", map[string]any{"path": p, "content": tc.after}), submit(f, "approve"))
			} else {
				f.then(f.calls("write_file", map[string]any{"path": p, "content": tc.after}, "shell", map[string]any{"command": tc.command}), submit(f, "approve"))
			}
			var out Outcome
			r := e.reviewed(func(in *Input) { in.Outcome = &out })
			if !tc.land {
				want := 1
				if tc.name == "start byte drift" {
					want = 70
				}
				if r.exit != want || e.head() != start || len(f.reviewRequests()) != 0 {
					t.Fatalf("drift was not refused before review: exit %d %s %v", r.exit, r.shown(), r.err)
				}
				if want == 70 {
					contains(t, "refusal", r.err.Error(), "before bytes do not match the original file")
				}
				return
			}
			if r.exit != 0 || e.head() == start || len(f.reviewRequests()) == 0 || len(out.Checks) == 0 {
				t.Fatalf("replacement did not land after verification and review: exit %d %s", r.exit, r.shown())
			}
			eq(t, "verified tree", e.gitOut("rev-parse", "HEAD^{tree}"), out.Tree)
			eq(t, "replacement", e.run("git", "show", "HEAD:"+p), "Feature: edited\n")
			eq(t, "retained steps", e.run("git", "show", "HEAD:features/steps/other__steps.js"), "// other steps\n")
		})
	}
}

func TestApprovedReplacementIsInPlaceBeforeTheBuilder(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		land          bool
		wantExtra     string
	}{
		{"builder leaves it alone", "cat " + replacedPath + " > " + seenPath, true, ""},
		{"builder stages the removal of a retired file", "cat " + replacedPath + " > " + seenPath + "; git rm -q retired.txt", true, ""},
		{"builder changes it", "cat " + replacedPath + " > " + seenPath + "; echo more >> " + replacedPath, false, ""},
		{"builder stages bytes the candidate lacks", "cat " + replacedPath + " > " + seenPath + "; echo one > extra.txt; git add extra.txt; echo two > extra.txt", true, "two\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := historyCandidateEnv(t)
			cfg, err := project.LoadConfig(e.root)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Protect = []string{replacedPath}
			e.writeConfig(cfg)
			e.write("retired.txt", "retired\n")
			e.run("git", "add", "retired.txt")
			e.run("git", "commit", "-qam", "protect history")
			proposal, err := json.Marshal([]map[string]any{{"path": replacedPath, "before": []byte("Feature: other\n"), "after": []byte("Feature: edited\n")}})
			if err != nil {
				t.Fatal(err)
			}
			e.write(project.IntentDir(testSlug)+"/protected-changes.json", string(proposal))
			e.approve()
			a, err := project.ReadApproval(e.root, testSlug)
			if err != nil {
				t.Fatal(err)
			}
			a.ProtectedDiffSHA256 = sha(proposal)
			if err := project.WriteApproval(e.root, *a); err != nil {
				t.Fatal(err)
			}
			start := e.head()
			f := e.prov
			f.then(f.calls("shell", map[string]any{"command": tc.command}), submit(f, "approve"))
			r := e.reviewed()
			eq(t, "seen by the builder", e.read(seenPath), "Feature: edited\n")
			if !tc.land {
				shown := r.shown() + fmt.Sprint(r.err)
				if r.exit == 0 || e.head() != start || !strings.Contains(shown, "candidate/baseline_changed") && !strings.Contains(shown, "the staged index changed") {
					t.Fatalf("got %d %s want a refusal without commit", r.exit, shown)
				}
				return
			}
			if r.exit != 0 || e.head() == start {
				t.Fatalf("got %d %s want landed commit\n%s", r.exit, r.shown(), r.errs)
			}
			eq(t, "replacement", e.run("git", "show", "HEAD:"+replacedPath), "Feature: edited\n")
			if tc.wantExtra != "" {
				eq(t, "committed extra.txt", e.run("git", "show", "HEAD:extra.txt"), tc.wantExtra)
			}
		})
	}
}

const (
	replacedPath = ".kogen/intents/other/acceptance.feature"
	seenPath     = "seen.txt"
)
