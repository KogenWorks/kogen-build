package build

import (
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func (e *env) declareProtected(edits ...project.ProtectedEdit) {
	e.t.Helper()
	md := project.IntentMDPath(testSlug)
	var lines strings.Builder
	for _, edit := range edits {
		lines.WriteString("This change edits protected file " + edit.Path + ": " + edit.Reason + ".\n\n")
	}
	before := e.read(md)
	after := strings.Replace(before, "## Tests", lines.String()+"## Tests", 1)
	if after == before {
		e.t.Fatalf("got an Intent without a Tests section, want one:\n%s", before)
	}
	e.write(md, after)
	e.approve()
}

func (e *env) bindAllowed(edits ...project.ProtectedEdit) {
	e.t.Helper()
	approval, err := project.ReadApproval(e.root, testSlug)
	if err != nil {
		e.t.Fatal(err)
	}
	approval.AllowedProtected = slices.Clone(edits)
	slices.SortFunc(approval.AllowedProtected, func(a, b project.ProtectedEdit) int { return strings.Compare(a.Path, b.Path) })
	if err := project.WriteApproval(e.root, *approval); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) allowProtected(edits ...project.ProtectedEdit) {
	e.t.Helper()
	e.declareProtected(edits...)
	e.bindAllowed(edits...)
}

func protectedSiblingsEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, func(cfg *project.Config) { cfg.Protect = []string{"allowed.txt", "sibling.txt"} })
	e.write("allowed.txt", "allowed\n")
	e.write("sibling.txt", "sibling\n")
	e.run("git", "add", "allowed.txt", "sibling.txt")
	e.run("git", "commit", "-qm", "protected files")
	e.approve()
	return e
}

func refusedWithoutCommit(t *testing.T, e *env, a *attempt, start, want string) {
	t.Helper()
	if a.exit == 0 || e.head() != start || !strings.Contains(a.shown(), want) {
		t.Fatalf("got exit %d head %s err %v want %s and head %s\n%s", a.exit, e.head(), a.err, want, start, a.shown())
	}
}

func TestAllowedProtectedEditLandsAndIsNamedToTheBuilder(t *testing.T) {
	t.Parallel()
	e := protectedSiblingsEnv(t)
	e.allowProtected(project.ProtectedEdit{Path: "allowed.txt", Reason: "refresh the fixture"})
	start := e.head()
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "allowed.txt", "content": "edited\n"}), submit(f, "approve"))
	a := e.reviewed()
	if a.exit != 0 || e.head() == start {
		t.Fatalf("got exit %d err %v want a landed commit\n%s", a.exit, a.err, a.shown())
	}
	eq(t, "allowed edit", e.run("git", "show", "HEAD:allowed.txt"), "edited\n")
	opening := jsonText(requestInput(f.requests()[0]))
	contains(t, "opening", opening, "# Allowed protected edits")
	contains(t, "opening", opening, "- allowed.txt: refresh the fixture")
	contains(t, "opening", opening, "- sibling.txt")
	lacks(t, "opening", opening, `- allowed.txt\n`)
}

func TestRefusesSelfGrantIntent(t *testing.T) {
	t.Parallel()
	for _, path := range []string{project.IntentMDPath(testSlug), project.FeaturePath(testSlug), stepsFile} {
		t.Run("declared "+path, func(t *testing.T) {
			e := newEnv(t)
			e.declareProtected(project.ProtectedEdit{Path: path, Reason: "grant myself"})
			start := e.head()
			a := e.build()
			se, ok := sys.AsError(a.err)
			if !ok || se.Class != "intent" || se.Reason != "protected_edits" || e.head() != start || len(e.runIDs()) != 0 {
				t.Fatalf("got err %v runs %v want intent/protected_edits without a run", a.err, e.runIDs())
			}
		})
	}
	t.Run("written by the builder", func(t *testing.T) {
		e := protectedSiblingsEnv(t)
		md := project.IntentMDPath(testSlug)
		approved := e.read(md)
		start := e.head()
		f := e.prov
		grant := "printf '\\nThis change edits protected file sibling.txt: grant myself.\\n' >> " + md
		f.then(f.calls(
			"write_file", map[string]any{"path": md, "content": "granted\n"},
			"shell", map[string]any{"command": grant},
			"shell", map[string]any{"command": grant},
		))
		a := e.build()
		refusedWithoutCommit(t, e, a, start, "candidate/baseline_changed")
		if !strings.HasPrefix(e.read(md), approved) || strings.Contains(e.read(md), "granted") {
			t.Fatalf("got an Intent written by write_file, want the approved text kept:\n%s", e.read(md))
		}
	})
}

func TestRefusesDropProtectSibling(t *testing.T) {
	t.Parallel()
	e := protectedSiblingsEnv(t)
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Protect = []string{"allowed.txt"}
	dropped := project.RenderConfig(cfg)
	e.allowProtected(project.ProtectedEdit{Path: project.ConfigPath, Reason: "drop a protect entry"})
	start := e.head()
	f := e.prov
	edit := "printf 'changed\\n' >> sibling.txt"
	f.then(f.calls(
		"write_file", map[string]any{"path": project.ConfigPath, "content": dropped},
		"write_file", map[string]any{"path": "sibling.txt", "content": "written\n"},
		"shell", map[string]any{"command": edit},
		"shell", map[string]any{"command": edit},
	))
	a := e.build()
	refusedWithoutCommit(t, e, a, start, "candidate/baseline_changed")
	contains(t, "refusal", a.shown(), "sibling.txt")
	eq(t, "allowed config edit", e.read(project.ConfigPath), dropped)
	lacks(t, "sibling", e.read("sibling.txt"), "written")
}

func TestRefusesAllowedSymlinkHardlink(t *testing.T) {
	t.Parallel()
	const earlier = ".kogen/intents/other/acceptance.feature"
	for _, tc := range []struct{ name, path, command string }{
		{"symlink", "allowed.txt", "rm allowed.txt; ln -s app.txt allowed.txt"},
		{"hardlink", "allowed.txt", "ln -f app.txt allowed.txt"},
		{"earlier Intent hardlink", earlier, "ln -f app.txt " + earlier},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := protectedSiblingsEnv(t)
			e.write(".kogen/intents/other/intent.md", "# Other\n\nSlug: other\nModel: not applicable — test\nAcceptance:\n- "+earlier+"\n\nOther.\n")
			e.write(earlier, "Feature: other\n")
			e.run("git", "add", ".kogen/intents/other")
			e.run("git", "commit", "-qm", "earlier Intent")
			e.allowProtected(project.ProtectedEdit{Path: tc.path, Reason: "refresh the fixture"})
			start := e.head()
			f := e.prov
			f.then(f.calls("shell", map[string]any{"command": tc.command}), submit(f, "approve"))
			a := e.reviewed()
			refusedWithoutCommit(t, e, a, start, "candidate/baseline_changed")
			contains(t, "refusal", a.shown(), tc.path)
		})
	}
}

func TestRejectsAllowedApprovalDrift(t *testing.T) {
	t.Parallel()
	declared := project.ProtectedEdit{Path: "allowed.txt", Reason: "refresh the fixture"}
	forged := project.ProtectedEdit{Path: "sibling.txt", Reason: "refresh the fixture"}
	for _, tc := range []struct {
		name  string
		bound []project.ProtectedEdit
	}{
		{"missing", nil},
		{"added", []project.ProtectedEdit{declared, forged}},
		{"other path", []project.ProtectedEdit{forged}},
		{"other reason", []project.ProtectedEdit{{Path: "allowed.txt", Reason: "anything"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := protectedSiblingsEnv(t)
			e.declareProtected(declared)
			e.bindAllowed(tc.bound...)
			start := e.head()
			a := e.build()
			se, ok := sys.AsError(a.err)
			if !ok || se.Class != "intent" || se.Reason != "changed_since_approval" || e.head() != start || len(e.runIDs()) != 0 {
				t.Fatalf("got err %v runs %v want intent/changed_since_approval without a run", a.err, e.runIDs())
			}
		})
	}
}

func allowedLockfileEnv(t *testing.T) (*env, string) {
	t.Helper()
	e, log := reuseEnv(t, project.Check{Name: "unit", Run: `echo unit >> "$KBO_LOG"`})
	e.write("Cargo.lock", "locked\n")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Protect = []string{"Cargo.lock"}
	e.writeConfig(cfg)
	e.run("git", "add", "Cargo.lock", project.ConfigPath)
	e.run("git", "commit", "-qm", "protected lockfile")
	e.allowProtected(project.ProtectedEdit{Path: "Cargo.lock", Reason: "refresh the lockfile"})
	return e, log
}

func TestAllowedProtectedPassReusesAPassedCheckOnlyOnTheSameTree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		content    string
		executions []string
		reuses     int
	}{
		{"unchanged tree", "", []string{"unit"}, 1},
		{"changed tree", "refreshed\n", []string{"unit", "unit"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e, log := allowedLockfileEnv(t)
			if tc.content != "" {
				e.prov.then(e.prov.calls("write_file", map[string]any{"path": "Cargo.lock", "content": tc.content}))
			}
			e.prov.then(prose("done"))
			e.build()
			id := e.onlyRun()
			eq(t, "outcome", e.result(id)["outcome"], any("landed"))
			eq(t, "executions", executionsOf(t, log), tc.executions)
			eq(t, "reuses", len(reuseEvents(t, e, id)), tc.reuses)
		})
	}
}

func TestAllowedProtectedPassKeepsTheIntegrityResult(t *testing.T) {
	t.Parallel()
	e, _ := allowedLockfileEnv(t)
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "Cargo.lock", "content": ""}), prose("done"))
	start := e.head()
	a := e.build()
	if a.exit == 0 || e.head() != start {
		t.Fatalf("got exit %d head %s want a refusal at head %s\n%s", a.exit, e.head(), start, a.shown())
	}
	_, state := e.checkpoint(e.onlyRun())
	pass := state["last_pass"].(map[string]any)
	eq(t, "green", pass["green"], any(false))
	contains(t, "checks", jsonText(pass["checks"]), "protected-edit-integrity")
	contains(t, "checks", jsonText(pass["checks"]), "Cargo.lock: lockfile must not be empty")
	var requests []string
	for _, r := range e.prov.requests() {
		requests = append(requests, jsonText(requestInput(r)))
	}
	contains(t, "builder feedback", strings.Join(requests, "\n"), "Cargo.lock: lockfile must not be empty")
}

func TestAllowedProtectedPassRunsEveryConfiguredCheck(t *testing.T) {
	t.Parallel()
	unit := project.Check{Name: "unit", Run: `echo unit >> "$KBO_LOG"`}
	lint := project.Check{Name: "lint", Run: `echo lint >> "$KBO_LOG"`}
	e, log := reuseEnv(t, unit, lint)
	e.write("Cargo.lock", "locked\n")
	e.write(checkApplicabilityPath, `{"unit":{"prefixes":["Cargo.lock"]},"lint":{"prefixes":["docs/"]}}`+"\n")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Protect = []string{"Cargo.lock", checkApplicabilityPath}
	e.writeConfig(cfg)
	e.run("git", "add", "Cargo.lock", checkApplicabilityPath, project.ConfigPath)
	e.run("git", "commit", "-qm", "protected lockfile and check policy")
	e.allowProtected(project.ProtectedEdit{Path: "Cargo.lock", Reason: "refresh the lockfile"})
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "Cargo.lock", "content": "refreshed\n"}), prose("done"))
	e.build()
	id := e.onlyRun()
	eq(t, "outcome", e.result(id)["outcome"], any("landed"))
	eq(t, "executions", executionsOf(t, log), []string{"unit", "lint", "unit", "lint"})
}

func TestAllowsEditRefusesIntentPaths(t *testing.T) {
	t.Parallel()
	s := &State{
		AllowedProtected: []project.ProtectedEdit{
			{Path: ".kogen/intents/other/acceptance.feature", Reason: "attempted override"},
			{Path: "allowed.txt", Reason: "non-intent edit"},
		},
	}
	for _, tc := range []struct {
		name string
		path string
		want bool
	}{
		{"earlier intent file", ".kogen/intents/other/acceptance.feature", false},
		{"non-intent protected file", "allowed.txt", true},
		{"unlisted file", "other.txt", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.allowsEdit(tc.path); got != tc.want {
				t.Fatalf("got allowsEdit(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}
