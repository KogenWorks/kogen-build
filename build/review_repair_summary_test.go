package build

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

func landedLines(out string) []string { return strings.Split(strings.TrimRight(out, "\n"), "\n") }

// indexOfLinePrefix returns the index of the first line with the prefix, or -1.
func indexOfLinePrefix(lines []string, prefix string) int {
	for i, l := range lines {
		if strings.HasPrefix(l, prefix) {
			return i
		}
	}
	return -1
}

func landedExternalReview(t *testing.T, extra ...string) []string {
	t.Helper()
	e := newEnv(t)
	e.useLineup("")
	f := newLineupExec(t)
	f.review = func(n int, root string, in executor.Input, task executor.Task) (executor.RoundResult, error) {
		lineupWriteApp(t, root, "repaired\n")
		for _, p := range extra {
			writeFile(t, filepath.Join(root, p), "reviewer file\n", 0o644)
		}
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
	a := e.build(withLineup(f))
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	return landedLines(a.out.String())
}

func TestLandedSummaryNamesExternalReviewRepair(t *testing.T) {
	t.Parallel()
	lines := landedLines(strings.Join(landedExternalReview(t), "\n"))
	i := indexOfLinePrefix(lines, "  review: approved")
	if i < 0 || lines[i+1] != "  review repaired: app.txt" || !strings.HasPrefix(lines[i+2], "  repairs: ") {
		t.Fatalf("review repaired line is not between review and repairs:\n%s", strings.Join(lines, "\n"))
	}
}

func TestLandedSummaryOmitsLineForBuilderRepair(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "count", Run: "! grep -qx red app.txt"}}
	})
	e.prov.then(
		e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}),
	)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	out := a.out.String()
	if !strings.Contains(out, "  repairs: 1 ") || strings.Contains(out, "review repaired") {
		t.Fatalf("summary:\n%s", out)
	}
}

func TestLandedSummaryCapsRepairedPaths(t *testing.T) {
	t.Parallel()
	lines := landedExternalReview(t, "r1.txt", "r2.txt", "r3.txt", "r4.txt", "r5.txt", "r6.txt")
	if indexOfLinePrefix(lines, "  review repaired: app.txt, r1.txt, r2.txt, r3.txt, r4.txt, and 2 more") < 0 {
		t.Fatalf("summary:\n%s", strings.Join(lines, "\n"))
	}
}

func TestLandedSummaryNamesNativeReviewRepair(t *testing.T) {
	t.Parallel()
	e := newEnv(t, func(c *project.Config) {
		c.Checks = []project.Check{{Name: "count", Run: "! grep -qx red app.txt"}}
	})
	f := e.prov
	f.then(
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "green\n"}),
	)
	f.then(f.calls(append(writeApp("reviewer repair\n"), "submit_review", map[string]any{"verdict": "approve", "findings": []any{}})...))
	a := e.reviewed()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	lines := landedLines(a.out.String())
	i := indexOfLinePrefix(lines, "  review: approved")
	if i < 0 || lines[i+1] != "  review repaired: app.txt" || !strings.HasPrefix(lines[i+2], "  repairs: 1 ") {
		t.Fatalf("summary:\n%s", a.out.String())
	}

	// A review interrupted and resumed before it approves still names the repaired paths.
	e = newEnv(t)
	e.prov.then(landScript(e.prov)...)
	session := json.RawMessage(`{"input":[{"role":"user","content":"review"}]}`)
	first := &scriptedReviewer{review: func(ctx context.Context, b *Attempt, pass verify.Pass) (Approved, error) {
		b.Review++
		b.LastReview = &ReviewRecord{N: b.Review, Verdict: "pending", Findings: []map[string]any{}}
		if err := b.Save(Continuation{Stage: StageReview, Pass: &pass, Review: session}); err != nil {
			return Approved{}, err
		}
		return Approved{}, sys.Fail("provider", "unavailable", "the reviewer's provider is down", 4)
	}}
	if a := e.build(func(in *Input) { in.Reviewer = first }); a.exit != 4 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	second := &scriptedReviewer{resume: func(ctx context.Context, b *Attempt) (Approved, error) {
		writeFile(t, filepath.Join(b.Root, "app.txt"), "resumed reviewer repair\n", 0o644)
		pass, err := b.Verify(ctx)
		if err != nil {
			return Approved{}, err
		}
		rec := ReviewRecord{N: b.Review, Verdict: "approve", Findings: []map[string]any{}, Tree: pass.Tree}
		b.LastReview = &rec
		return Approved{Pass: pass, Review: rec}, nil
	}}
	r := e.resume(e.onlyRun(), func(in *ResumeInput) { in.Reviewer = second })
	if r.exit != 0 || !strings.Contains(r.out.String(), "\n  review repaired: app.txt\n") {
		t.Fatalf("resume exit %d\n%s", r.exit, r.shown())
	}
}

// TestLandedSummaryNamesNativeLineup: a native landing names its distinct configured builder
// and reviewer immediately under the landed header, before the unchanged completion lines.
func TestLandedSummaryNamesNativeLineup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.setRole("build", "  build: {provider: chatgpt, model: gpt-6.1-terra, effort: high}\n")
	e.setRole("review", "  review: {provider: chatgpt, model: gpt-6.1-sol, effort: low}\n")
	e.run("git", "commit", "-qm", "native lineup")
	e.approve()
	e.prov.then(landScript(e.prov)...)
	start := e.head()
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	if e.commitsSince(start) != "1" {
		t.Fatalf("not exactly one commit:\n%s", a.out.String())
	}
	lines := landedLines(a.out.String())
	i := indexOfLinePrefix(lines, "landed ")
	if i < 0 || len(lines) < i+6 ||
		lines[i+1] != "  build model: chatgpt/gpt-6.1-terra (high)" ||
		lines[i+2] != "  review model: chatgpt/gpt-6.1-sol (low)" ||
		lines[i+3] != "  checks: acceptance 2/2, model not applicable" ||
		lines[i+4] != "  review: approved" ||
		!strings.HasPrefix(lines[i+5], "  repairs: 0 · tokens: 2 · time: ") {
		t.Fatalf("lineup lines do not follow the landing header in order:\n%s", a.out.String())
	}
}

// TestLandedSummaryNamesExternalLineup: a mixed lineup names its native builder and its
// external reviewer explicitly, without the builder's credential or private endpoint values,
// and keeps the review repair and executor spend lines.
func TestLandedSummaryNamesExternalLineup(t *testing.T) {
	t.Parallel()
	const key = "lineup-summary-test-key-not-real"
	const route = "/lineup-summary-private/v1"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != route+"/chat/completions" || r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "unexpected fixture request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"lineup-summary","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"type":"function","id":"write","function":{"name":"write_file","arguments":"{\"path\":\"app.txt\",\"content\":\"candidate\\n\"}"}},{"type":"function","id":"finish","function":{"name":"finish","arguments":"{\"summary\":\"done\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t)
	e.setRole("build", "  build: {provider: openai-compatible, model: local-builder, effort: medium, base_url: "+srv.URL+route+"}\n")
	e.setRole("review", "  review: {executor: claude-code, model: claude-opus-5-5, effort: xhigh}\n")
	e.run("git", "commit", "-qm", "mixed lineup")
	e.approve()
	e.credentials()
	writeFile(t, filepath.Join(e.home, ".kogen", "credentials", "openai-compatible.json"),
		jsonText(map[string]any{"provider": "openai-compatible", "api_key": key, "origin": srv.URL}), 0o600)

	f := newLineupExec(t)
	f.review = func(_ int, root string, _ executor.Input, _ executor.Task) (executor.RoundResult, error) {
		lineupWriteApp(t, root, "repaired\n")
		return executor.RoundResult{Structured: verdictJSON("approve")}, nil
	}
	start := e.head()
	a := e.build(withLineup(f), func(in *Input) { in.Client.HTTP = srv.Client() })
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	if e.commitsSince(start) != "1" {
		t.Fatalf("not exactly one commit:\n%s", a.out.String())
	}
	terminal := a.out.String() + a.errs.String()
	for _, private := range []string{key, srv.URL, route} {
		if strings.Contains(terminal, private) {
			t.Fatalf("private value %q appeared in the terminal output:\n%s", private, terminal)
		}
	}
	lines := landedLines(a.out.String())
	i := indexOfLinePrefix(lines, "landed ")
	if i < 0 || len(lines) < i+8 ||
		lines[i+1] != "  build model: openai-compatible/local-builder (medium)" ||
		lines[i+2] != "  review model: external claude-code/claude-opus-5-5 (xhigh)" ||
		lines[i+3] != "  checks: acceptance 2/2, model not applicable" ||
		lines[i+4] != "  review: approved" ||
		lines[i+5] != "  review repaired: app.txt" ||
		!strings.HasPrefix(lines[i+6], "  repairs: 1 · tokens: 2 · time: ") ||
		lines[i+7] != "  review executor: claude-code (harness-reported tokens input=unknown cached=unknown output=unknown reasoning=unknown, estimate unknown)" {
		t.Fatalf("lineup and completion lines do not follow the landing header in order:\n%s", a.out.String())
	}
}
