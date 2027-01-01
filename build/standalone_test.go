package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/KogenAI/kogen-loop/sys"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
)

func TestStandaloneBuildEvidence(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "kogen-build")
	cmd := exec.Command("go", "build", "-o", bin, "../cmd/kogen-build")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	for _, stopped := range []bool{false, true} {
		t.Run(map[bool]string{false: "landed", true: "stopped"}[stopped], func(t *testing.T) {
			e := newEnv(t, func(c *project.Config) {
				c.Checks = []project.Check{{Name: "first", Run: "true"}, {Name: "second", Run: "true"}}
			})
			e.credentials()
			e.prov.then(landScript(e.prov)...)
			if stopped {
				e.prov.then(refused())
			} else {
				e.prov.then(submit(e.prov, "approve"))
			}
			// An unrelated older run must not supply evidence for this invocation.
			decoy := filepath.Join(e.root, ".kogen/local/runs/00000000")
			writeFile(t, filepath.Join(decoy, "checkpoint.json"), `{"candidate":"decoy","state":{"last_pass":{"checks":[{"name":"decoy"}]}}}`, 0600)
			cmd := exec.Command(bin, "build", "--project", e.root, "--slug", testSlug)
			cmd.Env = isolatedEnv("HOME="+e.home, "KOGEN_PROVIDER_URL="+e.prov.srv.URL, "KOGEN_AUTH_URL="+e.prov.srv.URL)
			stdout, err := cmd.Output()
			if !stopped && err != nil {
				t.Fatalf("run: %v %s", err, cmd.Stderr)
			}
			if stopped && err == nil {
				t.Fatal("expected stop")
			}
			var result struct {
				Exit   int    `json:"exit_code"`
				Tree   string `json:"tree"`
				Checks []any  `json:"checks"`
			}
			if err := json.Unmarshal(stdout, &result); err != nil {
				t.Fatalf("json: %v %s stderr %s", err, stdout, cmd.Stderr)
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(stdout, &raw); err != nil {
				t.Fatalf("raw json: %v %s", err, stdout)
			}
			if _, exists := raw["pre_failing_checks"]; exists {
				t.Fatalf("all-green standalone JSON unexpectedly includes pre_failing_checks: %s", stdout)
			}
			dirs, err := os.ReadDir(filepath.Join(e.root, ".kogen/local/runs"))
			if err != nil {
				t.Fatal(err)
			}
			var id string
			for _, d := range dirs {
				if d.Name() != "00000000" {
					id = d.Name()
				}
			}
			if id == "" {
				t.Fatalf("no run: %s", cmd.Stderr)
			}
			doc, state := e.checkpoint(id)
			pass := state["last_pass"].(map[string]any)
			if result.Tree != doc["candidate"] || len(result.Checks) != 2 || !reflect.DeepEqual(any(result.Checks), pass["checks"]) {
				t.Fatalf("result %s checkpoint checks %v", stdout, pass["checks"])
			}
			if !stopped && (result.Exit != 0 || strippedTree(t, e, result.Tree) != e.gitOut("rev-parse", "HEAD^{tree}") || e.jsonFile(e.runPath(id, "review-1.json"))["verdict"] != "approve") {
				t.Fatalf("not landed: %s", stdout)
			}
			if stopped && result.Exit == 0 {
				t.Fatalf("not stopped: %s", stdout)
			}
		})
	}
}

func TestStandaloneOutcomeUsesReportedStop(t *testing.T) {
	t.Parallel()
	// The integration above exercises ordinary stops; context exhaustion is translated
	// by the phase before reporting and must retain that same structured error.
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	repo, err := git.Open(dir, sys.New().Env)
	if err != nil {
		t.Fatal(err)
	}
	b := &Attempt{repo: repo, State: State{Start: repo.Head(), Config: &project.Config{Models: map[string]project.Role{"build": {Model: "test"}}}}}
	var outcome Outcome
	recordOutcome(&outcome, b, sys.Fail("provider", "context_too_long", "too long", 1))
	if outcome.Error == nil || outcome.Error.Class != "candidate" || outcome.Error.Reason != "context_exhausted" {
		t.Fatalf("reported stop: %#v", outcome.Error)
	}
}

func TestStandaloneResumeRefusesUnrecordedBuild(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "kogen-build")
	if b, err := exec.Command("go", "build", "-o", bin, "../cmd/kogen-build").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	dir := t.TempDir()
	gitEnv := isolatedEnv()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = gitEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	cmd := exec.Command(bin, "resume", "--project", dir, "--id", "0a1b2c3d")
	cmd.Env = isolatedEnv("HOME=" + t.TempDir())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("exit status: %v, want 1; stdout %s stderr %s", err, stdout.String(), stderr.String())
	}
	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	var result struct {
		Exit  int `json:"exit_code"`
		Error *struct {
			Category string `json:"category"`
			Kind     string `json:"kind"`
			Message  string `json:"message"`
		} `json:"error"`
	}
	if err := dec.Decode(&result); err != nil {
		t.Fatalf("json: %v %s", err, stdout.String())
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		t.Fatalf("stdout holds more than one JSON value: %v %q %s", err, extra, stdout.String())
	}
	const message = "Build 0a1b2c3d: no Build with this id in this checkout; kogen intent list lists Build attempts"
	if result.Exit != 1 || result.Error == nil || result.Error.Category != "candidate" || result.Error.Kind != "resume_unsupported" || result.Error.Message != message {
		t.Fatalf("result %s", stdout.String())
	}
	if runs, err := os.ReadDir(filepath.Join(dir, ".kogen/local/runs")); err == nil && len(runs) > 0 {
		t.Fatalf("refusal created runs: %v", runs)
	} else if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	status := exec.Command("git", "status", "--porcelain")
	status.Dir = dir
	status.Env = gitEnv
	if out, err := status.CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("checkout changed: %v %q", err, out)
	}
}

func TestStandalonePreFailingChecks(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "kogen-build")
	if b, err := exec.Command("go", "build", "-o", bin, "../cmd/kogen-build").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{
			{Name: "broken", Run: `grep -qx fixed broken.txt || { echo BROKEN-CHECK; exit 3; }`},
			{Name: "passing", Run: `echo PASSING-OK`},
		}
	})
	e.committing(map[string]string{"broken.txt": "bad\n"})
	e.credentials()
	e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "requested edit\n"}))
	cmd := exec.Command(bin, "build", "--project", e.root, "--slug", testSlug)
	cmd.Env = isolatedEnv("HOME="+e.home, "KOGEN_PROVIDER_URL="+e.prov.srv.URL, "KOGEN_AUTH_URL="+e.prov.srv.URL)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err == nil {
		t.Fatalf("expected non-zero exit when out-of-scope pre-failing check stays red; stdout %s stderr %s", stdout, stderr.String())
	}
	var res struct {
		Exit             int               `json:"exit_code"`
		PreFailingChecks []PreFailingCheck `json:"pre_failing_checks"`
		Error            *struct {
			Category string `json:"category"`
			Kind     string `json:"kind"`
			Message  string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stdout, &res); err != nil {
		t.Fatalf("json: %v %s stderr %s", err, stdout, stderr.String())
	}
	eq(t, "exit_code", res.Exit, 1)
	eq(t, "pre_failing_checks", res.PreFailingChecks, []PreFailingCheck{{Name: "broken", FailedBeforeAnyEdit: true}})
	if res.Error == nil || res.Error.Category != "environment" || res.Error.Kind != "repo_pre_failing" {
		t.Fatalf("error = %+v, want environment/repo_pre_failing", res.Error)
	}
}
