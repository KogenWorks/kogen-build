//go:build kogen_history_acceptance

package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/tools"
)

func historyAcceptanceRepo(t *testing.T) (*Attempt, string, string) {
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
	otherFeature := ".kogen/intents/other/acceptance.feature"
	otherIntent := ".kogen/intents/other/intent.md"
	for rel, content := range map[string]string{
		otherIntent:   "# Other\n",
		otherFeature:  "Feature: other\n",
		"allowed.txt": "original\n",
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

	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(otherFeature)), []byte("Feature: edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", otherFeature)
	runGit("commit", "-qm", "edited")
	candTree := runGit("rev-parse", "HEAD^{tree}")
	runGit("reset", "--hard", start)

	a := &Attempt{
		State: State{
			Root:  root,
			Slug:  "current",
			Start: start,
			AllowedProtected: []project.ProtectedEdit{
				{Path: otherFeature, Reason: "attempted override"},
				{Path: "allowed.txt", Reason: "non-intent edit"},
			},
		},
		repo: git.New(root, nil),
	}
	return a, otherFeature, candTree
}

func TestBuildRefuseIntentHistoryEdits_RefuseWrite(t *testing.T) {
	a, otherFeature, _ := historyAcceptanceRepo(t)
	call := tools.Call{
		Name:      "write_file",
		Arguments: `{"path":"` + otherFeature + `","content":"Feature: edited\n"}`,
		Item: map[string]any{
			"type":      "function_call",
			"call_id":   "c1",
			"name":      "write_file",
			"arguments": `{"path":"` + otherFeature + `","content":"Feature: edited\n"}`,
		},
	}
	msg, err := a.refuseHistoricalWrite(call)
	if err != nil {
		t.Fatalf("refuseHistoricalWrite error: %v", err)
	}
	if !strings.Contains(msg, "refused:") || !strings.Contains(msg, "other") {
		t.Fatalf("got refusal %q for %s, want refusal naming earlier Intent other", msg, otherFeature)
	}
}

func TestBuildRefuseIntentHistoryEdits_HistoricalChanges(t *testing.T) {
	a, otherFeature, candTree := historyAcceptanceRepo(t)
	refused, retired, _, err := a.historicalChanges(candTree)
	if err != nil {
		t.Fatalf("historicalChanges error: %v", err)
	}
	if !slices.Contains(refused, otherFeature) {
		t.Fatalf("got refused=%v retired=%v, want %s in refused", refused, retired, otherFeature)
	}
	if slices.Contains(retired, otherFeature) {
		t.Fatalf("got %s in retired=%v, want it refused", otherFeature, retired)
	}
}

func TestBuildRefuseIntentHistoryEdits_AllowsEdit(t *testing.T) {
	a, otherFeature, _ := historyAcceptanceRepo(t)
	if a.allowsEdit(otherFeature) {
		t.Fatalf("got allowsEdit(%q) = true, want false", otherFeature)
	}
	if !a.allowsEdit("allowed.txt") {
		t.Fatalf("got allowsEdit(%q) = false, want true", "allowed.txt")
	}
}
