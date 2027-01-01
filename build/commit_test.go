package build

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
)

// stageOtherIntent stages an Intent of another Build, which must stay out of the candidate.
func (e *env) stageOtherIntent() {
	e.write(".kogen/intents/staged/draft.md", "caller staged this Intent\n")
	e.run("git", "add", ".kogen/intents/staged/draft.md")
}

func (e *env) staged() string { return e.gitOut("diff", "--cached", "--name-only") }

// waitForRound waits for the marker of a native round's held child. It returns the round's
// error and true when the round returned first, and nil and false once the marker exists. There
// is no deadline: the polling interval only rechecks those two events.
func waitForRound(path string, done <-chan error) (error, bool) {
	for {
		if _, err := os.Stat(path); err == nil {
			return nil, false
		}
		select {
		case err := <-done:
			return err, true
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// releaseOnCleanup returns the release file that a held shell child waits for, outside the
// checkout root. The file is created by a cleanup, so register it before the test's own
// interrupt-and-join cleanup: cleanups run last-registered-first, and the child is released only
// after the round has been stopped and joined.
func releaseOnCleanup(t *testing.T) string {
	release := filepath.Join(t.TempDir(), "release")
	t.Cleanup(func() {
		if err := os.WriteFile(release, nil, 0o600); err != nil {
			t.Errorf("release the held child: %v", err)
		}
	})
	return release
}

// holdScript is the shell command of a held child: it runs setup, then waits for release.
func holdScript(setup, release string) string {
	return setup + "; while [ ! -e '" + release + "' ]; do sleep 0.05; done"
}

// waitForRunning waits, with no deadline, for the marker of a background Build's held child; a
// Build that ends first is a failure, and the caller's cleanup interrupts and joins one that is
// still held.
func waitForRunning(t *testing.T, path string, done <-chan struct{}, a *attempt) {
	t.Helper()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-done:
			if _, err := os.Stat(path); err == nil {
				return
			}
			t.Fatalf("build ended before %s appeared: %s", path, a.shown())
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestACommitHookThatRejectsLeavesEditsAndRestoresTheStagedIntentIndex(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/release_behavior_test.exs: GIT-5/GIT-8 a rejecting commit hook leaves edits and restores the staged Intent index
	e := newEnv(t)
	e.stageOtherIntent()
	e.hook("pre-commit", "echo 'hook says no' >&2\nexit 1\n")
	e.prov.then(landScript(e.prov)...)
	start, index := e.head(), e.state()["index"]
	a := e.build()
	eq(t, "exit", a.exit, 3)
	out := a.out.String()
	contains(t, "stdout", out, "failed fixture: commit_failed (Build "+e.onlyRun()+")\n")
	contains(t, "stdout", out, "environment/commit_failed: git commit failed (status 1); the verified changes are left uncommitted\n  hook says no\n")
	contains(t, "stdout", out, "  edited: app.txt\n")
	eq(t, "head", e.head(), start)
	eq(t, "app.txt", e.read("app.txt"), "candidate\n")
	eq(t, "index", e.state()["index"], index)
	eq(t, "staged", e.staged(), ".kogen/intents/staged/draft.md")
	if _, err := os.Stat(project.ApprovalPath(e.root, testSlug)); err != nil {
		t.Fatal("the approval of a Build that did not land must stay")
	}
	res := e.result(e.onlyRun())
	eq(t, "outcome", res["outcome"], any("commit_failed"))
	stop := res["terminal_stop"].(map[string]any)
	eq(t, "stop phase", stop["phase"], any("commit"))
	eq(t, "stop reason", stop["reason"], any(map[string]any{"category": "environment", "kind": "commit_failed"}))
	eq(t, "no invented repair", stop["repair"], nil)
	eq(t, "no invented evidence", stop["evidence"], nil)
	eq(t, "outcome stop", eventsNamed(e.events(e.onlyRun()), "outcome")[0]["terminal_stop"], any(stop))
	// A definite failure with HEAD unchanged is resumable (it commits only).
	facts := e.jsonFile(filepath.Join(e.root, ".kogen/local/facts", e.onlyRun()+".json"))
	eq(t, "resume_status", facts["resume_status"], any("potentially_available"))
}

func TestAHookThatEditsTheCommitIsUndoneAndTheIndexRestored(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/release_behavior_test.exs: GIT-6/GIT-8 an editing hook is undone and the original staged Intent index is restored
	e := newEnv(t)
	e.stageOtherIntent()
	e.hook("pre-commit", "printf hooked >> app.txt\ngit add app.txt\n")
	e.prov.then(landScript(e.prov)...)
	start, index := e.head(), e.state()["index"]
	a := e.build()
	eq(t, "exit", a.exit, 1)
	contains(t, "stdout", a.out.String(), "candidate/hook_changed_commit: a commit hook changed app.txt; the commit was undone and the changes are left in place\n")
	eq(t, "head", e.head(), start)
	eq(t, "index", e.state()["index"], index)
	eq(t, "app.txt", e.read("app.txt"), "candidate\nhooked")
	eq(t, "outcome", e.result(e.onlyRun())["outcome"], any("hook_changed_commit"))
}

func strippedTree(t *testing.T, e *env, tree string) string {
	t.Helper()
	out, err := treeWithoutIntentDir(git.New(e.root, e.git), tree, testSlug)
	if err != nil {
		t.Fatalf("treeWithoutIntentDir(%s): %v", tree, err)
	}
	return out
}

func shownStart(t *testing.T, e *env, start, candidate string) string {
	t.Helper()
	out, err := startWithIntentDirOf(git.New(e.root, e.git), start, candidate, testSlug)
	if err != nil {
		t.Fatalf("startWithIntentDirOf(%s, %s): %v", start, candidate, err)
	}
	return short(out)
}

func TestOtherIntentsStayOutOfTheCandidateAndTheCommit(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: VER-10/GIT-4 excludes new siblings in another uncommitted Intent folder
	e := newEnv(t)
	e.stageOtherIntent()
	e.write(".kogen/intents/staged/notes.md", "an untracked sibling\n")
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		"write_file", map[string]any{"path": ".kogen/intents/staged/late.md", "content": "created during the Build\n"}))
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	files := e.gitOut("ls-tree", "-r", "--name-only", "HEAD")
	lacks(t, "commit", files, ".kogen/intents/staged")
	lacks(t, "commit", files, ".kogen/intents/fixture")
	for _, p := range []string{"intent.md", "acceptance.feature"} {
		if _, err := os.Stat(filepath.Join(e.root, ".kogen/intents/fixture", p)); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"draft.md", "notes.md", "late.md"} {
		if _, err := os.Stat(filepath.Join(e.root, ".kogen/intents/staged", p)); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func TestSigningIsHonoured(t *testing.T) {
	t.Parallel()
	// ExUnit: lib/kogen/build.ex landed/3 (GIT-6: signed when the user's configuration signs)
	e := newEnv(t)
	gpg := filepath.Join(t.TempDir(), "fake-gpg")
	os.WriteFile(gpg, []byte("#!/bin/sh\ncat >/dev/null\necho '[GNUPG:] SIG_CREATED ' >&2\nprintf -- '-----BEGIN PGP SIGNATURE-----\\n\\nZmFrZQ==\\n-----END PGP SIGNATURE-----\\n'\n"), 0o755)
	e.run("git", "config", "gpg.program", gpg)
	e.run("git", "config", "user.signingkey", "TESTKEY")
	e.run("git", "config", "commit.gpgsign", "true")
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	contains(t, "commit", e.gitOut("cat-file", "commit", "HEAD"), "gpgsig ")
}

func TestASigningFailureLeavesTheChangesUncommitted(t *testing.T) {
	t.Parallel()
	// ExUnit: lib/kogen/build.ex commit/3 (the user's signing applies; a failing signer stops the commit)
	e := newEnv(t)
	gpg := filepath.Join(t.TempDir(), "failing-gpg")
	os.WriteFile(gpg, []byte("#!/bin/sh\ncat >/dev/null\necho 'no secret key' >&2\nexit 2\n"), 0o755)
	e.run("git", "config", "gpg.program", gpg)
	e.run("git", "config", "user.signingkey", "TESTKEY")
	e.run("git", "config", "commit.gpgsign", "true")
	e.prov.then(landScript(e.prov)...)
	start := e.head()
	a := e.build()
	eq(t, "exit", a.exit, 3)
	contains(t, "stdout", a.out.String(), "environment/commit_failed: git commit failed (status 128); the verified changes are left uncommitted\n")
	eq(t, "head", e.head(), start)
	eq(t, "app.txt", e.read("app.txt"), "candidate\n")
}

func TestAProviderFailureLeavesEditsAndRestoresTheIndexAndResumes(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/release_behavior_test.exs: GIT-8 a provider failure leaves edits and restores the staged Intent index
	e := newEnv(t)
	e.stageOtherIntent()
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		failure(400, "invalid_request_error", "stop"))
	index := e.state()["index"]
	a := e.build()
	eq(t, "exit", a.exit, 4)
	id := e.onlyRun()
	out := a.out.String()
	contains(t, "stdout", out, "failed fixture: refused (Build "+id+")\n")
	contains(t, "stdout", out, "provider/refused: ")
	contains(t, "stdout", out, "  edited: app.txt\n")
	eq(t, "index", e.state()["index"], index)
	eq(t, "app.txt", e.read("app.txt"), "red\n")
	res := e.result(id)
	eq(t, "outcome", res["outcome"], any("refused"))
	pf, _ := res["provider_failure"].(map[string]any)
	if pf == nil || pf["http_status"] != float64(400) {
		t.Fatalf("provider_failure %v", res["provider_failure"])
	}
	if len(eventsNamed(e.events(id), "outcome")) != 1 || eventsNamed(e.events(id), "outcome")[0]["provider_failure"] == nil {
		t.Fatal("the outcome event lacks the provider failure")
	}
	attempts := eventsNamed(e.events(id), "provider_attempt")
	last := attempts[len(attempts)-1]["provider"].(map[string]any)
	eq(t, "failed attempt outcome", last["outcome"], any("failed"))
	// The provider failure is resumable: the same conversation continues and lands.
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
	r := e.resume(id)
	if r.exit != 0 {
		t.Fatalf("exit %d\n%s", r.exit, r.shown())
	}
	contains(t, "resume", r.out.String(), "landed fixture ")
}

func TestContextLengthExhaustionStopsTheBuild(t *testing.T) {
	t.Parallel()
	// ExUnit: lib/kogen/build.ex stopped/2 (context_too_long becomes candidate/context_exhausted)
	e := newEnv(t)
	e.prov.then(failure(400, "context_length_exceeded", "too long"))
	a := e.build()
	eq(t, "exit", a.exit, 1)
	contains(t, "stdout", a.out.String(), "candidate/context_exhausted: the conversation no longer fits gpt-6.1-sol's context; edits are left in place\n")
	eq(t, "outcome", e.result(e.onlyRun())["outcome"], any("context_exhausted"))
}

func TestAnInterruptedStartupRestoresTheIndexAndCannotResume(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: GIT-8/CLI-7 restores the saved index and reports an interrupted startup
	marker := filepath.Join(t.TempDir(), "setup-waiting")
	e := newEnv(t, func(c *project.Config) { c.Setup = []string{"touch " + marker + "; sleep 600"} })
	e.stageOtherIntent()
	index := e.state()["index"]
	a, done := e.start()
	t.Cleanup(func() { a.s.Interrupt("SIGINT"); <-done })
	waitForRunning(t, marker, done, a)
	a.s.Interrupt("SIGINT")
	<-done
	eq(t, "exit", a.exit, 130)
	id := e.onlyRun()
	contains(t, "stdout", a.out.String(), "stopped fixture: interrupted (Build "+id+")\n")
	eq(t, "index", e.state()["index"], index)
	r := e.resume(id)
	eq(t, "resume exit", r.exit, 1)
	contains(t, "resume", r.shown(), "uncertain startup boundary")
}

func TestStartupStagesThatFailRestoreTheIndex(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: GIT-8 restores the saved index when startup setup/tools fails
	for name, mutate := range map[string]func(c *project.Config){
		"setup": func(c *project.Config) { c.Setup = []string{"echo setup-broke; exit 4"} },
		"tool": func(c *project.Config) {
			c.Checks = []project.Check{{Name: "missing", Run: "kogen-no-such-tool-fixture"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, mutate)
			e.stageOtherIntent()
			index := e.state()["index"]
			a := e.build()
			eq(t, "exit", a.exit, 3)
			eq(t, "index", e.state()["index"], index)
			switch name {
			case "setup":
				contains(t, "stdout", a.out.String(), "environment/setup_failed: Setup setup-1 failed (status=4).\n  setup-broke\n")
			case "tool":
				contains(t, "stdout", a.out.String(), "environment/tool_missing: kogen-no-such-tool-fixture is not available")
			}
			eq(t, "requests", e.prov.count(), 0)
		})
	}
}

func TestAHookThatChangesTheApprovedBaselineStopsTheBuild(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: AUT-2 stops a preflight hook that changes the approved baseline
	e := newEnv(t)
	e.hook("commit-msg", "printf changed >> "+stepsFile+"\n")
	a := e.build()
	eq(t, "exit", a.exit, 1)
	contains(t, "stdout", a.out.String(), "candidate/baseline_changed: the Build changed acceptance files: "+stepsFile)
	eq(t, "requests", e.prov.count(), 0)
}

func TestACommitInterruptedDuringPostcommitIsUndone(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: CLI-7 undoes a commit interrupted during postcommit validation
	e := newEnv(t)
	marker := filepath.Join(t.TempDir(), "hook-waiting")
	e.hook("post-commit", "touch "+marker+"\nsleep 600\n")
	e.prov.then(landScript(e.prov)...)
	start := e.head()
	a, done := e.start()
	t.Cleanup(func() { a.s.Interrupt("SIGINT"); <-done })
	waitForRunning(t, marker, done, a)
	a.s.Interrupt("SIGINT")
	<-done
	eq(t, "exit", a.exit, 130)
	eq(t, "head", e.head(), start)
	id := e.onlyRun()
	contains(t, "stdout", a.out.String(), "stopped fixture: interrupted (Build "+id+")\n")
	eq(t, "outcome", e.result(id)["outcome"], any("interrupted"))
	if staged := e.staged(); staged != "" {
		t.Fatalf("index not restored: %s", staged)
	}
}

func TestCleanVerificationOfTheCandidateFeedsBackWhatChanged(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: clean checks input mutations cannot certify the workspace; clean setup failure returns command output
	e := newEnv(t, func(c *project.Config) {
		c.Setup = []string{"if grep -qx candidate app.txt; then echo clean-setup-failure; exit 17; fi"}
	})
	f := e.prov
	opened := make(chan struct{})
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}), hang(opened))
	a, done := e.start()
	<-opened
	a.s.Interrupt("SIGINT")
	<-done
	eq(t, "exit", a.exit, 130)
	res := e.result(e.onlyRun())
	still := res["still_failing"].([]any)
	if len(still) != 1 || still[0] != "setup-1" {
		t.Fatalf("still_failing %v", still)
	}
	sent := fmt.Sprint(f.requests())
	if !strings.Contains(sent, "exit status 17") || !strings.Contains(sent, "clean-setup-failure") {
		t.Fatalf("requests %s", sent)
	}
	contains(t, "stdout", a.out.String(), "  still failing: setup-1\n")
	eq(t, "passes", res["passes"], any(float64(1)))
}

func TestChecksThatChangeTheCandidateCannotCertifyAPass(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: clean checks input mutations / workspace drift during clean checks cannot certify a pass
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "mutate", Run: "if grep -qx candidate app.txt; then printf 'mutated\\n' > app.txt; fi"}}
	})
	f := e.prov
	opened := make(chan struct{})
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}), hang(opened))
	a, done := e.start()
	<-opened
	a.s.Interrupt("SIGINT")
	<-done
	eq(t, "exit", a.exit, 130)
	eq(t, "app.txt", e.read("app.txt"), "candidate\n")
	still := e.result(e.onlyRun())["still_failing"].([]any)
	found := false
	for _, s := range still {
		if s == "verification" {
			found = true
		}
	}
	if !found {
		t.Fatalf("still_failing %v", still)
	}
	if sent := fmt.Sprint(f.requests()); !strings.Contains(sent, "Verification changed the worktree. Restore a stable tree and run all checks again.") {
		t.Fatalf("requests %s", sent)
	}
}

func TestALargeUnicodeStartupCheckIsRecordedCutAndTheBuildContinues(t *testing.T) {
	t.Parallel()
	// ExUnit: test/integration/build_boundaries_test.exs: CLI-9 records a successful large Unicode startup check and continues
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "startup", Run: "yes '€' | head -n 400000 | tr -d '\\n'"}}
	})
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	eq(t, "exit", a.exit, 0)
	contains(t, "stdout", a.out.String(), "landed fixture")
	var found map[string]any
	for _, ev := range eventsNamed(e.events(e.onlyRun()), "command_result") {
		if ev["name"] == "startup" {
			found = ev
		}
	}
	if found == nil {
		t.Fatal("no command_result for the startup check")
	}
	eq(t, "status", found["status"], any(float64(0)))
	output, _ := found["output"].(string)
	if !validUTF8(output) || len(output) > 1_048_576 {
		t.Fatalf("recorded output: %d bytes, valid %v", len(output), validUTF8(output))
	}
	contains(t, "recorded output", output, "cut in the run log")
}

func TestBuildAnthropicInvalidProviderFailureReachesResultAndOutcome(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.setRole("build", "  build: {provider: anthropic, model: claude-sonnet-5-5, effort: high}\n")
	e.run("git", "commit", "-qm", "anthropic build role")
	e.approve()
	dir := filepath.Join(e.home, ".kogen", "credentials")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key, _ := json.Marshal(map[string]any{"provider": "anthropic", "api_key": "sk-ant-FIXTURE-KEY"})
	if err := os.WriteFile(filepath.Join(dir, "anthropic.json"), key, 0o600); err != nil {
		t.Fatal(err)
	}
	e.prov.then(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"PRIVATE-PAYLOAD-MARKER\"}}\n\n")
	})
	a := e.build()
	id := e.onlyRun()
	res := e.result(id)
	want := map[string]any{"anthropic_invalid": "ordering_or_shape"}
	if !reflect.DeepEqual(res["provider_failure"], any(want)) {
		t.Fatalf("exit %d, result provider_failure = %v\n%s", a.exit, res["provider_failure"], a.shown())
	}
	outcomes := eventsNamed(e.events(id), "outcome")
	if len(outcomes) != 1 || !reflect.DeepEqual(outcomes[0]["provider_failure"], any(want)) {
		t.Fatalf("outcome events = %v", outcomes)
	}
	for _, text := range []string{jsonText(res), jsonText(outcomes), a.out.String()} {
		if strings.Contains(text, "PRIVATE-PAYLOAD-MARKER") {
			t.Fatalf("the raw payload leaked:\n%s", text)
		}
	}
}

func TestASecondShellEditOfAnAcceptanceFileInTheSameAttemptIsRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.prov
	before := e.head()
	edit := map[string]any{"command": "printf changed >> " + stepsFile}
	f.then(
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}, "shell", edit),
		f.calls("shell", edit),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
	a := e.build()
	eq(t, "exit", a.exit, 1)
	contains(t, "feedback", strings.Join(f.toolOutputs(), "\n"), "acceptance files cannot be edited")
	contains(t, "stdout", a.out.String(), "candidate/baseline_changed: the Build changed acceptance files: "+stepsFile)
	eq(t, "HEAD", e.head(), before)
}
