package build

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestListedHistory(t *testing.T) {
	for _, name := range []string{"exact", "mixed", "retire", "edit", "delete", "before", "after", "base", "approval", "marker", "missing", "substitute", "alias", "guard", "remove", "good", "bad"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, _ := historyCandidateEnv(t)
			path := ".kogen/intents/other/acceptance.feature"
			if name == "good" || name == "bad" {
				path = "README.md"
			}
			cfg, err := project.LoadConfig(e.root)
			if err != nil {
				t.Fatal(err)
			}
			if name == "mixed" {
				e.write(path, "Feature: other\n  Scenario: retained\n    Then keep\n  Scenario: obsolete\n    Then remove\n")
			}
			cfg.Protect = []string{path}
			e.writeConfig(cfg)
			e.run("git", "commit", "-qam", "protect history")
			other := "features/steps/other__steps.js"
			if name == "retire" {
				md := project.IntentMDPath(testSlug)
				e.write(md, strings.Replace(e.read(md), "## Tests", "This change retires features/steps/other__steps.js.\n\n## Tests", 1))
			}
			before, after := e.read(path), "Feature: edited\n"
			if name == "mixed" {
				after = "Feature: other\n  Scenario: retained\n    Then keep\n"
			}
			listed := path
			if name == "before" {
				before += "x"
			}
			if name == "alias" {
				listed = "./" + path
			}
			proposal, err := json.Marshal([]map[string]any{{"path": listed, "before": []byte(before), "after": []byte(after)}})
			if err != nil {
				t.Fatal(err)
			}
			side := project.IntentDir(testSlug) + "/protected-changes.json"
			e.write(side, string(proposal))
			e.approve()
			a, err := project.ReadApproval(e.root, testSlug)
			if err != nil {
				t.Fatal(err)
			}
			a.ProtectedDiffSHA256 = sha(proposal)
			switch name {
			case "base":
				a.Base = e.gitOut("rev-parse", "HEAD^")
			case "marker":
				a.ProtectedDiffSHA256 = sha([]byte("different"))
			case "approval":
				a.SHA256 = sha([]byte("stale"))
			case "substitute":
				e.write(side, string(proposal)+"\n")
			case "missing":
				e.run("rm", side)
			}
			if err := project.WriteApproval(e.root, *a); err != nil {
				t.Fatal(err)
			}
			if name != "alias" && name != "before" && name != "missing" && name != "substitute" {
				intent, err := project.LoadIntent(e.root, testSlug)
				if err != nil {
					t.Fatal(err)
				}
				diff, err := intent.ProtectedDiff()
				if err != nil || string(diff) != string(proposal) {
					t.Fatalf("got %s %v want approved proposal", diff, err)
				}
			}
			cmd := "printf 'Feature: edited\\n' > " + path
			switch name {
			case "mixed":
				cmd = "printf 'Feature: other\\n  Scenario: retained\\n    Then keep\\n' > " + path
			case "edit":
				cmd += "; echo changed >> " + other
			case "delete", "retire":
				cmd += "; rm " + other
			case "guard":
				cmd += "; echo '# changed' >> .kogen/project.yaml"
			case "after":
				cmd += "; echo changed >> " + path
			case "remove":
				cmd = "rm " + path
			}
			start := e.head()
			f := e.prov
			f.then(f.calls("shell", map[string]any{"command": cmd}), submit(f, "approve"))
			var out Outcome
			r := e.reviewed(func(in *Input) { in.Outcome = &out })
			switch name {
			case "exact", "mixed", "retire", "good", "bad":
				if r.exit != 0 || e.head() == start || len(f.reviewRequests()) == 0 || len(out.Checks) == 0 {
					t.Fatalf("got %d %s want verified reviewed commit", r.exit, r.shown())
				}
				eq(t, "verified tree", e.gitOut("rev-parse", "HEAD^{tree}"), out.Tree)
				if name == "bad" {
					after = before
				}
				eq(t, "approved blob", e.run("git", "show", "HEAD:"+path), after)
				if name == "retire" {
					eq(t, "retired", e.gitOut("ls-tree", "HEAD", "--", other), "")
				} else {
					eq(t, "retained", e.run("git", "show", "HEAD:"+other), "// other steps\n")
				}
			default:
				if r.exit != 1 || e.head() != start || len(f.reviewRequests()) != 0 {
					t.Fatalf("got %d %s want refusal before review without commit", r.exit, r.shown())
				}
				if name == "edit" || name == "delete" {
					historyCandidateRefusal(t, r, other)
					if strings.Contains(r.shown(), "historical files: "+path) {
						t.Error("got refusal of approved file, want only unlisted change")
					}
				}
			}
		})
	}
}
