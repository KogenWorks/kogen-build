package build

import (
	"strings"
	"testing"
)

func TestRetirementProse(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		allowed    bool
	}{
		{"affirmative", "This change retires Intent other.", true},
		{"negative", "This change does not retire Intent other.", false},
		{"html comment", `<!--
This change retires Intent other.
-->`, false},
		{"indented code", "    This change retires Intent other.", false},
		{"fenced code", "```\nThis change retires Intent other.\n```", false},
		{"mismatched fence", "```\n~~~\nThis change retires Intent other.\n```", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owners, _, _ := retirementSentences(tc.text)
			if owners["other"] != tc.allowed {
				t.Fatalf("retirement authority: %v", owners)
			}
		})
	}
}

func TestRetiredScenarioFiles(t *testing.T) {
	for _, tc := range []struct {
		name, feature, approval string
		allowed                 bool
	}{
		{"single", "Feature: x\n Scenario: one\n", "This change retires scenario one of Intent other.", true},
		{"example shared", "Feature: x\n Scenario: one\n Example: two\n", "This change retires scenario one of Intent other.", false},
		{"other language", "# language: fr\n Feature: x\n Scenario: one\n Scénario: deux\n", "This change retires scenario one of Intent other.", false},
		{"shared", "Feature: x\n Scenario: one\n Scenario: two\n", "This change retires scenario one of Intent other.", false},
		{"both", "Feature: x\n Scenario: one\n Scenario: two\n", "This change retires scenario one of Intent other.\nThis change retires scenario two of Intent other.", true},
		{"empty", "Feature: x\n", "This change retires scenario one of Intent other.", false},
		{"docstring", "Feature: x\n Scenario: one\n  Given text\n   \"\"\"\n Scenario: fake\n   \"\"\"\n", "This change retires scenario one of Intent other.", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := historyCandidateEnv(t)
			e.write(".kogen/intents/other/acceptance.feature", tc.feature)
			e.run("git", "add", ".kogen/intents/other/acceptance.feature")
			e.run("git", "commit", "-qm", "scenario fixture")
			// Use the real Build gate, not a candidate working-tree file, as the source.
			p := ".kogen/intents/fixture/intent.md"
			e.write(p, strings.Replace(e.read(p), "## Tests", tc.approval+"\n\n## Tests", 1))
			e.approve()
			e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}, "shell", map[string]any{"command": "rm .kogen/intents/other/acceptance.feature"}))
			a := e.build()
			if (a.exit == 0) != tc.allowed {
				t.Fatalf("exit %d: %s %v", a.exit, a.shown(), a.err)
			}
		})
	}
}

func TestMixedRetirementRejectsEveryUnrelatedChange(t *testing.T) {
	e, marker := historyCandidateEnv(t)
	p := ".kogen/intents/fixture/intent.md"
	e.write(p, strings.Replace(e.read(p), "## Tests", "This change retires features/steps/other__steps.js.\n\n## Tests", 1))
	e.approve()
	start := e.head()
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}, "shell", map[string]any{"command": "rm features/steps/other__steps.js features/steps/other__driver/main.go .kogen/intents/other/intent.md"}))
	a := e.build()
	historyCandidateRefusal(t, a, "features/steps/other__driver/main.go", ".kogen/intents/other/intent.md", "other", "request", "retirement")
	historyCandidateNoCheckRan(t, marker)
	if e.head() != start {
		t.Fatal("mixed candidate committed")
	}
}

func TestRetirementNotice(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		retired    bool
	}{
		{"ordinary", "Keep history.", false},
		{"retirement", "This change retires Intent other.", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &Attempt{}
			b.IntentText = tc.text
			notice := b.historyNotice()
			for _, phrase := range []string{"request", "approved Intent", "before attempting edits"} {
				if !strings.Contains(notice, phrase) {
					t.Errorf("missing %q: %s", phrase, notice)
				}
			}
			if tc.retired {
				for _, phrase := range []string{"shell rm", "never edited", "frozen approved baseline"} {
					if !strings.Contains(notice, phrase) {
						t.Errorf("missing %q: %s", phrase, notice)
					}
				}
			}
		})
	}
}

func TestRetirementOnCommitFailureResume(t *testing.T) {
	e, _ := historyCandidateEnv(t)
	p := ".kogen/intents/fixture/intent.md"
	e.write(p, strings.Replace(e.read(p), "## Tests", "This change retires Intent other.\n\n## Tests", 1))
	e.approve()
	e.failingSigner()
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}, "shell", map[string]any{"command": "rm features/steps/other__steps.js"}))
	a := e.build()
	if a.exit != 3 {
		t.Fatalf("commit failure: %d %s", a.exit, a.shown())
	}
	id := e.onlyRun()
	e.fixSigner()
	r := e.resume(id)
	if r.exit != 0 {
		t.Fatalf("resume: %d %s", r.exit, r.shown())
	}
	if !strings.Contains(r.shown(), "retired other: features/steps/other__steps.js") || strings.Contains(r.shown(), "retired other: .kogen/intents/other/intent.md") {
		t.Fatalf("incorrect retired summary: %s", r.shown())
	}
	if !strings.Contains(e.gitOut("diff", "--name-status", "HEAD^", "HEAD"), "D\tfeatures/steps/other__steps.js") {
		t.Fatal("deletion not committed")
	}
}

func TestOverlappingRetirementOwners(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		allowed    bool
	}{
		{"modern named", "features/steps/other__steps.js", true},
		{"modern other owner", "features/steps/other-more__steps.js", false},
		{"legacy other owner", "features/steps/other_more_steps.js", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := historyCandidateEnv(t)
			e.committing(map[string]string{".kogen/intents/other-more/intent.md": "# Other more\n", "features/steps/other-more__steps.js": "// step\n", "features/steps/other_more_steps.js": "// legacy\n"})
			p := ".kogen/intents/fixture/intent.md"
			e.write(p, strings.Replace(e.read(p), "## Tests", "This change retires Intent other.\n\n## Tests", 1))
			e.approve()
			e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}, "shell", map[string]any{"command": "rm " + tc.path}))
			a := e.build()
			if (a.exit == 0) != tc.allowed {
				t.Fatalf("exit %d %s", a.exit, a.shown())
			}
		})
	}
}
