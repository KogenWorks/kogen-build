//go:build kogen_edit_line_acceptance

package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/tools"
)

func editLineAcceptanceRepo(t *testing.T, allowed []project.ProtectedEdit) (*Attempt, string, string, string) {
	t.Helper()
	root := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-q")
	first := "features/steps/other__steps.js"
	second := "features/steps/third__steps.js"
	for rel, content := range map[string]string{
		".kogen/intents/other/intent.md": "# Other\n",
		".kogen/intents/third/intent.md": "# Third\n",
		first:                            "// other steps\n",
		second:                           "// third steps\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit("add", "-A")
	runGit("commit", "-qm", "start")
	start := runGit("rev-parse", "HEAD")

	for _, rel := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte("// edited\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit("add", first, second)
	runGit("commit", "-qm", "edited")
	candTree := runGit("rev-parse", "HEAD^{tree}")
	runGit("reset", "--hard", start)

	a := &Attempt{
		State: State{
			Root:             root,
			Slug:             "current",
			Start:            start,
			AllowedProtected: allowed,
		},
		repo: git.New(root, nil),
	}
	return a, first, second, candTree
}

func TestKogenBuildHistoryRefusalEditLine_TwoFiles(t *testing.T) {
	a, first, second, candTree := editLineAcceptanceRepo(t, nil)
	err := a.historyIntact(candTree)
	if err == nil {
		t.Fatal("got nil error, want history_changed refusal")
	}
	msg := err.Error()
	for _, p := range []string{first, second} {
		want := "This change edits protected file " + p + ": <reason>."
		if strings.Count(msg, want) != 1 {
			t.Fatalf("got %d occurrences of %q in %q", strings.Count(msg, want), want, msg)
		}
	}
	if !strings.Contains(msg, "retirement") {
		t.Fatalf("got refusal %q without retirement named", msg)
	}
}

func TestKogenBuildHistoryRefusalEditLine_SingleWrite(t *testing.T) {
	a, first, _, _ := editLineAcceptanceRepo(t, nil)
	call := tools.Call{
		Name:      "write_file",
		Arguments: `{"path":"` + first + `","content":"// edited\n"}`,
		Item: map[string]any{
			"type":      "function_call",
			"call_id":   "c1",
			"name":      "write_file",
			"arguments": `{"path":"` + first + `","content":"// edited\n"}`,
		},
	}
	msg, err := a.refuseHistoricalWrite(call)
	if err != nil {
		t.Fatalf("refuseHistoricalWrite error: %v", err)
	}
	want := "This change edits protected file " + first + ": <reason>."
	if strings.Count(msg, want) != 1 {
		t.Fatalf("got %d occurrences of %q in %q", strings.Count(msg, want), want, msg)
	}
	if !strings.Contains(msg, "retirement") {
		t.Fatalf("got refusal %q without retirement named", msg)
	}
}

func TestKogenBuildHistoryRefusalEditLine_AllowedEdits(t *testing.T) {
	first := "features/steps/other__steps.js"
	second := "features/steps/third__steps.js"
	a, _, _, candTree := editLineAcceptanceRepo(t, []project.ProtectedEdit{
		{Path: first, Reason: "update first step"},
		{Path: second, Reason: "update second step"},
	})
	for _, p := range []string{first, second} {
		call := tools.Call{
			Name:      "write_file",
			Arguments: `{"path":"` + p + `","content":"// edited\n"}`,
			Item: map[string]any{
				"type":      "function_call",
				"call_id":   "c1",
				"name":      "write_file",
				"arguments": `{"path":"` + p + `","content":"// edited\n"}`,
			},
		}
		msg, err := a.refuseHistoricalWrite(call)
		if err != nil {
			t.Fatalf("refuseHistoricalWrite(%s) error: %v", p, err)
		}
		if msg != "" {
			t.Fatalf("got refusal %q for allowed path %s, want empty", msg, p)
		}
	}
	if err := a.historyIntact(candTree); err != nil {
		t.Fatalf("got historyIntact error %v, want nil for allowed paths", err)
	}
}
