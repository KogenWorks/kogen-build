package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestActiveMovedHeadWithCallerIndex(t *testing.T) {
	e := newEnv(t)
	e.credentials()
	bin := filepath.Join(t.TempDir(), "kogen-build")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/kogen-build").CombinedOutput(); err != nil {
		t.Fatalf("compile CLI: %v %s", err, out)
	}
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}))
	f.then(func(w http.ResponseWriter, r *http.Request) {
		e.write("caller-change.txt", "caller\n")
		e.run("git", "add", "--", "caller-change.txt")
		e.run("git", "commit", "-q", "-m", "Caller change")
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"})(w, r)
	})
	cmd := exec.Command(bin, "build", "--project", e.root, "--slug", testSlug)
	cmd.Env = isolatedEnv("HOME="+e.home, "KOGEN_PROVIDER_URL="+f.srv.URL, "KOGEN_AUTH_URL="+f.srv.URL)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("exit: %v stdout %s stderr %s", err, &out, &stderr)
	}
	var result struct {
		ExitCode int `json:"exit_code"`
		Error    struct {
			Category string `json:"category"`
			Kind     string `json:"kind"`
			Message  string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 1 || result.Error.Category != "candidate" || result.Error.Kind != "head_moved" || strings.Contains(result.Error.Message, "the staged index changed") {
		t.Fatalf("unexpected result: %s", &out)
	}
	eq(t, "caller commit", e.gitOut("log", "-1", "--format=%s"), "Caller change")
	eq(t, "candidate retained", e.read("app.txt"), "candidate\n")
	eq(t, "caller file retained", e.read("caller-change.txt"), "caller\n")
}
