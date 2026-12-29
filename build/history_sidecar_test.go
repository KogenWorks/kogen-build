package build

import (
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestAllowedHistoryEditAndRetirementNeedNoProtectPattern(t *testing.T) {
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
		{"edit and retire", "printf 'Feature: edited\\n' > " + feature + "; rm " + third, "", true},
		{"unlisted edit", "printf 'Feature: edited\\n' > " + feature + "; rm " + third + "; echo changed >> " + driver, "history_changed", false},
		{"unretired deletion in the allowed Intent", "printf 'Feature: edited\\n' > " + feature + "; rm " + steps, "history_changed", false},
		{"deletion of the allowed file", "rm " + feature + " " + third, "history_changed", false},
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
			e.allowProtected(project.ProtectedEdit{Path: feature, Reason: "update the scenario"})
			start := e.head()
			f := e.prov
			f.then(f.calls("shell", map[string]any{"command": tc.command}), submit(f, "approve"))
			var out Outcome
			r := e.reviewed(func(in *Input) { in.Outcome = &out })
			if !tc.land {
				if r.exit != 1 || e.head() != start || len(f.reviewRequests()) != 0 || !strings.Contains(r.shown(), "candidate/"+tc.refusal) {
					t.Fatalf("got %d %s want candidate/%s before review without commit", r.exit, r.shown(), tc.refusal)
				}
				if tc.name == "unlisted edit" {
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
			eq(t, "allowed edit", e.run("git", "show", "HEAD:"+feature), "Feature: edited\n")
			eq(t, "retired", e.gitOut("ls-tree", "HEAD", "--", third), "")
			eq(t, "retained", e.run("git", "show", "HEAD:"+driver), "package main\n")
		})
	}
}
