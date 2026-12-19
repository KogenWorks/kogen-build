package build

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// An approved replacement of an earlier Intent's file, with no protect pattern naming it, lands
// together with the retirement of a file of another earlier Intent, and a Build may not touch
// any other earlier file. A file of the Intent whose file is replaced is part of its approved
// coverage: it cannot be retired.
func TestApprovedHistoryReplacementAndRetirementNeedNoProtectPattern(t *testing.T) {
	const (
		feature = ".kogen/intents/other/acceptance.feature"
		steps   = "features/steps/other__steps.js"
		third   = "features/steps/third__steps.js"
		driver  = "features/steps/third__driver/main.go"
	)
	for _, tc := range []struct {
		name, command, refusal string
		land                   bool
	}{
		{"replace and retire", "printf 'Feature: edited\\n' > " + feature + "; rm " + third, "", true},
		{"unlisted edit", "printf 'Feature: edited\\n' > " + feature + "; rm " + third + "; echo changed >> " + driver, "history_changed", false},
		{"retire in the replaced Intent", "printf 'Feature: edited\\n' > " + feature + "; rm " + steps, "baseline_changed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := historyCandidateEnv(t)
			e.write(".kogen/intents/other/intent.md", "# Other\n\nSlug: other\nModel: not applicable — test\nAcceptance:\n- "+feature+"\n- "+steps+"\n\nOther.\n")
			e.write(".kogen/intents/third/intent.md", "# Third\n\nSlug: third\nModel: not applicable — test\nAcceptance:\n- "+third+"\n- "+driver+"\n\nThird.\n")
			e.write(third, "// third steps\n")
			e.write(driver, "package main\n")
			e.run("git", "add", "-A")
			e.run("git", "commit", "-qm", "valid historical Intents")
			md := project.IntentMDPath(testSlug)
			e.write(md, strings.Replace(e.read(md), "## Tests", "This change retires "+third+".\n\n## Tests", 1))
			proposal, err := json.Marshal([]map[string]any{{"path": feature, "before": []byte("Feature: other\n"), "after": []byte("Feature: edited\n")}})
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
			var out Outcome
			r := e.reviewed(func(in *Input) { in.Outcome = &out })
			if !tc.land {
				if r.exit != 1 || e.head() != start || len(f.reviewRequests()) != 0 || !strings.Contains(r.shown(), "candidate/"+tc.refusal) {
					t.Fatalf("got %d %s want candidate/%s before review without commit", r.exit, r.shown(), tc.refusal)
				}
				if tc.refusal == "history_changed" {
					historyCandidateRefusal(t, r, driver)
					if strings.Contains(r.shown(), "historical files: "+feature) || strings.Contains(r.shown(), third+",") {
						t.Errorf("got refusal of an approved change, want only the unlisted edit:\n%s", r.shown())
					}
				}
				return
			}
			if r.exit != 0 || e.head() == start || len(f.reviewRequests()) == 0 || len(out.Checks) == 0 {
				t.Fatalf("got %d %s want verified reviewed commit", r.exit, r.shown())
			}
			eq(t, "replacement", e.run("git", "show", "HEAD:"+feature), "Feature: edited\n")
			eq(t, "retired", e.gitOut("ls-tree", "HEAD", "--", third), "")
			eq(t, "retained", e.run("git", "show", "HEAD:"+driver), "package main\n")
		})
	}
}
