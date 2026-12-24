package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
)

const (
	screenSupport     = "features/support/world.js"
	screenDesignBlock = "```kogen-design-reference\n[{\"file\": \"approved.png\", \"capture\": \"taskDetail.png\", \"governs\": \"all\"}]\n```\n\n"
)

// screenProject is a screen project: an executable scripts/screen and a support file are
// committed, the Intent has a design reference and lists no step file, and its acceptance
// command (green only while app.txt holds "candidate", unless it always passes) logs app.txt
// of every run. prose joins the approved Intent.
type screenProject struct {
	*env
	runs string
}

func newScreenProject(t *testing.T, alwaysPasses bool, prose string, mutate ...func(*project.Config)) screenProject {
	t.Helper()
	dir := physical(t, t.TempDir())
	runs, script := filepath.Join(dir, "runs.log"), filepath.Join(dir, "accept.sh")
	reports := filepath.Dir(sharedAccept)
	red := "if ! grep -qx candidate app.txt; then cp '" + filepath.Join(reports, "red.ndjson") + "' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 1; fi\n"
	if alwaysPasses {
		red = ""
	}
	writeFile(t, script, "#!/bin/sh\ncat app.txt >> '"+runs+"'\n"+red+"cp '"+filepath.Join(reports, "green.ndjson")+"' \"$KOGEN_ACCEPTANCE_REPORT\"\n", 0o755)
	e := newEnv(t, append([]func(*project.Config){func(cfg *project.Config) { cfg.Acceptance.Run = script }}, mutate...)...)
	writeFile(t, filepath.Join(e.root, screenScript), "#!/bin/sh\n", 0o755)
	e.write(screenSupport, "// as committed\n")
	e.run("git", "add", screenScript, screenSupport)
	e.run("git", "commit", "-qm", "screen project")
	if err := os.Remove(filepath.Join(e.root, stepsFile)); err != nil {
		t.Fatal(err)
	}
	md := project.IntentMDPath(testSlug)
	intent := strings.Replace(e.read(md), "- "+stepsFile+"\n", "", 1)
	e.write(md, strings.Replace(intent, "## Tests", screenDesignBlock+prose+"## Tests", 1))
	e.approve()
	return screenProject{env: e, runs: runs}
}

func (p screenProject) ran(t *testing.T, want ...string) {
	t.Helper()
	log, err := os.ReadFile(p.runs)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(log)); !slices.Equal(got, want) {
		t.Errorf("acceptance ran over app.txt %q, want %q", got, want)
	}
}

// writes is a builder that writes app.txt and then does more.
func writes(t *testing.T, more func(root string)) *fakeExecutor {
	return newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		writeFile(t, filepath.Join(root, "app.txt"), "candidate\n", 0o644)
		if more != nil {
			more(root)
		}
		return executor.RoundResult{Ending: executor.EndFinish, Claim: "done"}, nil
	})
}

// screenLine is the one script line of a brief and its output folder.
func screenLine(t *testing.T, root string, brief executor.Brief) (folder string) {
	t.Helper()
	prefix := "\n# Looking at the screen\nThe lines below build the app, show the screen and write the capture and a side-by-side with the approved picture. That is the only way you run the app: run no acceptance scenario, no UI test, no simulator command and no full test suite yourself. The acceptance, the checks and the review run after you finish, and their failures come back to you.\n" +
		"scripts/screen taskDetail " + filepath.Join(root, ".kogen/local/knowledge/cited/approved.png") + " "
	_, rest, ok := strings.Cut(brief.Stable, prefix)
	if !ok {
		t.Fatalf("got %q, want the screen block and its script line", brief.Stable)
	}
	folder, _, _ = strings.Cut(rest, "\n")
	if strings.Contains(brief.Stable, "\nacceptance:") {
		t.Error("the screen Build's opening message has the acceptance command line")
	}
	return folder
}

func TestScreenBuildOpensWithTheScreenScriptAndCommitsAfterARedStartCommit(t *testing.T) {
	t.Parallel()
	p := newScreenProject(t, false, "")
	p.useExecutor("")
	start := p.head()
	reviews := 0
	f := writes(t, nil)
	a := p.build(withExecutor(f, &reviews))
	if a.exit != 0 || p.head() == start {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	folder := screenLine(t, p.root, f.tasks[0].Brief)
	if info, err := os.Stat(folder); err != nil || !info.IsDir() || strings.HasPrefix(folder, p.root+"/") {
		t.Errorf("output folder %q: %v, want a folder outside the checkout", folder, err)
	}
	for _, path := range []string{screenScript, screenSupport} {
		if !slices.Contains(f.tasks[0].Protected, path) {
			t.Errorf("protected %q, want %s", f.tasks[0].Protected, path)
		}
	}
	p.ran(t, "candidate", "baseline")
	var names []string
	for _, event := range p.events(p.onlyRun()) {
		name, _ := event["event"].(string)
		if green, _ := event["green"].(bool); name == "pass" && green {
			names = append(names, "green pass")
		}
		if name == "start_acceptance" {
			names = append(names, name)
			eq(t, "start", event["start"], any(start))
			got, err := json.Marshal(event["scenarios"])
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "scenarios", string(got), `[{"name":"First","result":"failed"},{"name":"Second","result":"failed"}]`)
		}
		if name == "commit" {
			names = append(names, name)
		}
	}
	eq(t, "events", strings.Join(names, ", "), "green pass, start_acceptance, commit")
}

func TestScreenBuildRefusesAnEditedJudge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, prose, path string }{
		{"a support file", "", screenSupport},
		{"the screen script", "", screenScript},
		{"a retired file", "This change retires " + screenSupport + ".\n\n", screenSupport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newScreenProject(t, false, tc.prose)
			p.useExecutor("")
			start := p.head()
			reviews := 0
			a := p.build(withExecutor(writes(t, func(root string) {
				writeFile(t, filepath.Join(root, tc.path), "#!/bin/sh\n# edited\n", 0o755)
			}), &reviews))
			if a.exit != 1 || p.head() != start || reviews != 0 {
				t.Fatalf("exit %d, reviews %d\n%s", a.exit, reviews, a.shown())
			}
			contains(t, "stdout", a.shown(), "candidate/baseline_changed: the Build changed acceptance files: "+tc.path)
		})
	}
}

func TestScreenBuildMayDeleteARetiredFile(t *testing.T) {
	t.Parallel()
	p := newScreenProject(t, false, "This change retires "+screenSupport+".\n\n")
	p.useExecutor("")
	reviews := 0
	f := writes(t, func(root string) {
		if err := os.Remove(filepath.Join(root, screenSupport)); err != nil {
			t.Error(err)
		}
	})
	a := p.build(withExecutor(f, &reviews))
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "retired", p.gitOut("ls-tree", "HEAD", "--", screenSupport), "")
	// The builder is not told that the file it may delete is protected; its tools still are.
	if strings.Contains(f.tasks[0].Brief.Stable, "\n- "+screenSupport+"\n") {
		t.Errorf("the opening message lists the retired %s as protected", screenSupport)
	}
	if !slices.Contains(f.tasks[0].Protected, screenSupport) {
		t.Errorf("protected %q, want the retired %s against edits", f.tasks[0].Protected, screenSupport)
	}
}

func TestScreenBuildStopsWhenTheAcceptancePassesOnTheStartCommit(t *testing.T) {
	t.Parallel()
	p := newScreenProject(t, true, "")
	p.useExecutor("")
	start := p.head()
	reviews := 0
	a := p.build(withExecutor(writes(t, nil), &reviews))
	if a.exit != 1 || p.head() != start || reviews != 0 {
		t.Fatalf("exit %d, reviews %d\n%s", a.exit, reviews, a.shown())
	}
	contains(t, "stdout", a.shown(), "candidate/acceptance_passes_on_base: every scenario already passes on the start commit")
	contains(t, "stdout", a.shown(), "scenario: First")
	contains(t, "stdout", a.shown(), "scenario: Second")
	p.ran(t, "candidate", "baseline")
}

func TestScreenBuildRecordsWhyTheStartCommitRunDidNotRun(t *testing.T) {
	t.Parallel()
	// Setup fails in the scratch copy of the start commit alone.
	p := newScreenProject(t, true, "", func(cfg *project.Config) {
		cfg.Setup = []string{`case "$PWD" in *kogen-start-*) exit 1;; esac`}
	})
	p.useExecutor("")
	start := p.head()
	reviews := 0
	a := p.build(withExecutor(writes(t, nil), &reviews))
	if a.exit != 0 || p.head() == start {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	var why []string
	for _, event := range p.events(p.onlyRun()) {
		if event["event"] == "start_acceptance" {
			text, _ := event["not_run"].(string)
			why = append(why, text)
		}
	}
	if len(why) != 1 || !strings.Contains(why[0], "setup_failed") {
		t.Errorf("start_acceptance not_run %q, want one naming the failed setup", why)
	}
	p.ran(t, "candidate")
}

func TestScreenBuildResumeDoesNotRepeatTheStartCommitRun(t *testing.T) {
	t.Parallel()
	p := newScreenProject(t, false, "")
	p.useExecutor("")
	p.failingSigner()
	reviews := 0
	a := p.build(withExecutor(writes(t, nil), &reviews))
	if a.exit != 3 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	p.fixSigner()
	r := p.resume(p.onlyRun())
	if r.exit != 0 || r.err != nil {
		t.Fatalf("exit %d err %v\n%s", r.exit, r.err, r.shown())
	}
	p.ran(t, "candidate", "baseline")
}

func TestScreenBuildLaterConversationNamesTheSameOutputFolder(t *testing.T) {
	t.Parallel()
	p := newScreenProject(t, false, "")
	p.useExecutor("")
	calls := 0
	f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		if calls++; calls == 1 {
			return executor.RoundResult{}, executor.Fail(executor.ReasonUsageLimit, "synthetic limit")
		}
		writeFile(t, filepath.Join(root, "app.txt"), "candidate\n", 0o644)
		return executor.RoundResult{Ending: executor.EndFinish, Claim: "done"}, nil
	})
	reviews := 0
	if a := p.build(withExecutor(f, &reviews)); !strings.Contains(a.shown(), "executor/usage_limit") {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	folder := screenLine(t, p.root, f.tasks[0].Brief)
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	r := p.resume(p.onlyRun(), func(in *ResumeInput) {
		in.External = func(project.Role) (executor.Executor, error) { return f, nil }
	})
	if r.exit != 0 || r.err != nil {
		t.Fatalf("exit %d err %v\n%s", r.exit, r.err, r.shown())
	}
	eq(t, "conversations", len(f.tasks), 2)
	eq(t, "folder", screenLine(t, p.root, f.tasks[1].Brief), folder)
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		t.Errorf("output folder %q of the later conversation: %v", folder, err)
	}
	p.ran(t, "candidate", "baseline")
}

func TestScreenBuildRecoveryLeavesTheAddedProtectionOutOfTheComparison(t *testing.T) {
	t.Parallel()
	flag := filepath.Join(physical(t, t.TempDir()), "red")
	p := newScreenProject(t, false, "", failingWhile(flag, project.FeaturePath(testSlug)))
	p.prov.then(
		p.prov.calls("shell", map[string]any{"command": "printf 'candidate\\n' > app.txt; touch '" + flag + "'"}),
		p.prov.calls("report_blocker", blockerReport(project.FeaturePath(testSlug))),
	)
	a := p.build()
	contains(t, "stdout", a.shown(), "candidate/build_blocked")
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	if r := p.recover(p.onlyRun(), filepath.Join(physical(t, t.TempDir()), "archive")); r.exit != 0 {
		t.Fatalf("exit %d\n%s", r.exit, r.shown())
	}
	eq(t, "recovered app.txt", p.read("app.txt"), "baseline\n")
}

func TestScreenBuildWithAnExactProtectedReplacementLands(t *testing.T) {
	t.Parallel()
	const feature = ".kogen/intents/other/acceptance.feature"
	p := newScreenProject(t, false, "")
	p.write(".kogen/intents/other/intent.md", "# Other\n\nSlug: other\nModel: not applicable — test\nAcceptance:\n- "+feature+"\n\nOther.\n")
	p.write(feature, "Feature: other\n")
	p.run("git", "add", ".kogen/intents/other")
	p.run("git", "commit", "-qm", "earlier Intent")
	proposal, err := json.Marshal([]map[string]any{{"path": feature, "before": []byte("Feature: other\n"), "after": []byte("Feature: edited\n")}})
	if err != nil {
		t.Fatal(err)
	}
	p.write(project.IntentDir(testSlug)+"/protected-changes.json", string(proposal))
	p.useExecutor("")
	approval, err := project.ReadApproval(p.root, testSlug)
	if err != nil {
		t.Fatal(err)
	}
	approval.ProtectedDiffSHA256 = sha(proposal)
	if err := project.WriteApproval(p.root, *approval); err != nil {
		t.Fatal(err)
	}
	reviews := 0
	a := p.build(withExecutor(writes(t, nil), &reviews))
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	eq(t, "replacement", p.run("git", "show", "HEAD:"+feature), "Feature: edited\n")
}
