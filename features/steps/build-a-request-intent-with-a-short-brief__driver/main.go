package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/KogenAI/kogen-build/build"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

type handler func(w http.ResponseWriter, r *http.Request)

type fakeProvider struct {
	srv    *httptest.Server
	mu     sync.Mutex
	bodies [][]byte
	script []handler
	next   int
	ids    atomic.Int64
}

func newFakeProvider() *fakeProvider {
	f := &fakeProvider{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

func (f *fakeProvider) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path != "/v1/responses" && r.URL.Path != "/v1/messages" && r.URL.Path != "/inference/go/openai/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	f.bodies = append(f.bodies, bytes.Clone(body))
	var h handler
	if f.next < len(f.script) {
		h = f.script[f.next]
	}
	f.next++
	f.mu.Unlock()
	if h == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"code":"invalid_request_error","message":"scripted provider exhausted","type":"invalid_request_error"}}`)
		return
	}
	h(w, r)
}

func (f *fakeProvider) requests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]map[string]any, len(f.bodies))
	for i, b := range f.bodies {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		out[i] = m
	}
	return out
}

func sse(items ...map[string]any) handler {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "req-driver")
		for i, it := range items {
			b, _ := core.EncodeJSON(map[string]any{"type": "response.output_item.done", "output_index": i, "item": it})
			_, _ = io.WriteString(w, "data: "+string(b)+"\n\n")
		}
		done, _ := core.EncodeJSON(map[string]any{"type": "response.completed", "response": map[string]any{"usage": map[string]any{
			"input_tokens": 1, "input_tokens_details": map[string]any{"cached_tokens": 0},
			"output_tokens": 1, "output_tokens_details": map[string]any{"reasoning_tokens": 0}}}})
		_, _ = io.WriteString(w, "data: "+string(done)+"\n\n")
	}
}

func (f *fakeProvider) writeAppCall() handler {
	args, _ := json.Marshal(map[string]any{"path": "app.txt", "content": "candidate\n"})
	id := f.ids.Add(1)
	return sse(map[string]any{
		"type": "function_call", "id": fmt.Sprintf("function-%d", id), "call_id": fmt.Sprintf("call-%d", id),
		"name": "write_file", "arguments": string(args),
	})
}

func says(text string) handler {
	return sse(map[string]any{
		"type": "message", "role": "assistant",
		"content": []any{map[string]any{"type": "output_text", "text": text}},
	})
}

type stubReviewer struct{}

func (stubReviewer) Review(_ context.Context, b *build.Attempt, pass verify.Pass) (build.Approved, error) {
	b.Review++
	rec := build.ReviewRecord{N: b.Review, Verdict: "approve", Findings: []map[string]any{}, Tree: pass.Tree}
	b.LastReview = &rec
	_ = b.Track()
	return build.Approved{Pass: pass, Review: rec}, nil
}

func (stubReviewer) Resume(_ context.Context, _ *build.Attempt) (build.Approved, error) {
	return build.Approved{}, fmt.Errorf("unexpected resume")
}

func isolatedEnv(extra ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return append(out, append([]string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}, extra...)...)
}

func runGit(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out)), nil
}

func writeFile(path, content string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), mode)
}

func seedCreds(home string) error {
	dir := filepath.Join(home, ".kogen", "credentials")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(filepath.Join(home, ".kogen"), 0o700)
	b, _ := json.Marshal(map[string]any{
		"client_id": "oaiapp_fake", "access_token": "fake-access-token", "refresh_token": "fake-refresh-token",
		"expires_at": time.Now().Unix() + 86400, "scope": "openid", "email": "driver@example.invalid",
	})
	return os.WriteFile(filepath.Join(dir, "chatgpt.json"), b, 0o600)
}

func requestInstructions(req map[string]any) string {
	if s, ok := req["instructions"].(string); ok {
		return s
	}
	items, _ := req["input"].([]any)
	if len(items) == 0 {
		return ""
	}
	dev, _ := items[0].(map[string]any)
	blocks, _ := dev["content"].([]any)
	if len(blocks) == 0 {
		return ""
	}
	text, _ := blocks[0].(map[string]any)["text"].(string)
	return text
}

func requestInput(req map[string]any) []any {
	items, _ := req["input"].([]any)
	if _, ok := req["instructions"]; !ok && len(items) > 0 {
		return items[1:]
	}
	return items
}

func openingBlocks(req map[string]any) []string {
	input := requestInput(req)
	if len(input) == 0 {
		return nil
	}
	first, _ := input[0].(map[string]any)
	content, _ := first["content"].([]any)
	out := make([]string, 0, len(content))
	for _, c := range content {
		m, _ := c.(map[string]any)
		t, _ := m["text"].(string)
		out = append(out, t)
	}
	return out
}

func makeGreenReport(feature, text string) (string, error) {
	scenarios, err := project.ParseGherkin(text)
	if err != nil {
		return "", err
	}
	type obj = map[string]any
	var children []any
	for i, s := range scenarios {
		var steps []any
		for j, st := range s.Steps {
			steps = append(steps, obj{"id": fmt.Sprintf("ast-step-%d-%d", i+1, j+1), "location": obj{"line": st.Line}, "keyword": st.Keyword})
		}
		children = append(children, obj{"scenario": obj{
			"id": fmt.Sprintf("ast-scenario-%d", i+1), "location": obj{"line": s.Line}, "steps": steps, "examples": []any{},
		}})
	}
	events := []obj{{"gherkinDocument": obj{"uri": feature, "feature": obj{"children": children}}}}
	for i, s := range scenarios {
		prefix := fmt.Sprintf("case-%d", i+1)
		var pickleSteps, testSteps []any
		for j, st := range s.Steps {
			id := fmt.Sprintf("%s-pickle-step-%d", prefix, j+1)
			pickleSteps = append(pickleSteps, obj{"id": id, "astNodeIds": []any{fmt.Sprintf("ast-step-%d-%d", i+1, j+1)}, "text": st.Text})
			testSteps = append(testSteps, obj{"id": fmt.Sprintf("%s-test-step-%d", prefix, j+1), "pickleStepId": id})
		}
		events = append(events,
			obj{"pickle": obj{"id": prefix + "-pickle", "uri": feature, "name": s.Name, "astNodeIds": []any{fmt.Sprintf("ast-scenario-%d", i+1)}, "steps": pickleSteps}},
			obj{"testCase": obj{"id": prefix + "-case", "pickleId": prefix + "-pickle", "testSteps": testSteps}},
			obj{"testCaseStarted": obj{"id": prefix + "-started", "testCaseId": prefix + "-case"}},
		)
		for _, ts := range testSteps {
			events = append(events, obj{"testStepFinished": obj{
				"testCaseStartedId": prefix + "-started", "testStepId": ts.(obj)["id"], "testStepResult": obj{"status": "PASSED"},
			}})
		}
		events = append(events, obj{"testCaseFinished": obj{"testCaseStartedId": prefix + "-started", "willBeRetried": false}})
	}
	lines := make([]string, len(events))
	for i, e := range events {
		b, err := core.EncodeJSON(e)
		if err != nil {
			return "", err
		}
		lines[i] = string(b)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func setupRepo(slug, intentText, featureText string, withScreen bool, checkRun string) (root, home string, cleanup func(), err error) {
	base, err := os.MkdirTemp("", "kogen-req-driver-")
	if err != nil {
		return "", "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(base) }
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	root = filepath.Join(base, "repo")
	home = filepath.Join(base, "home")
	aux := filepath.Join(base, "aux")
	hooks := filepath.Join(base, "hooks")
	for _, d := range []string{root, home, aux, hooks} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			cleanup()
			return "", "", nil, err
		}
	}
	gitEnv := isolatedEnv()
	if _, err := runGit(root, gitEnv, "init", "-q", "--initial-branch=main"); err != nil {
		cleanup()
		return "", "", nil, err
	}
	cfgFile, err := os.OpenFile(filepath.Join(root, ".git", "config"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	_, _ = fmt.Fprintf(cfgFile, "[user]\n\tname = Kogen Driver\n\temail = driver@example.invalid\n[commit]\n\tgpgsign = false\n[core]\n\thooksPath = \"%s\"\n", hooks)
	_ = cfgFile.Close()

	if err := writeFile(filepath.Join(root, "README.md"), "# Fixture project\nunique-readme-marker\n", 0o644); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if err := writeFile(filepath.Join(root, "app.txt"), "baseline\n", 0o644); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if err := writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n", 0o644); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if withScreen {
		if err := writeFile(filepath.Join(root, "scripts/screen"), "#!/bin/sh\nexit 0\n", 0o755); err != nil {
			cleanup()
			return "", "", nil, err
		}
	}

	acceptRun := "exit 99"
	if featureText != "" {
		report, err := makeGreenReport(project.FeaturePath(slug), featureText)
		if err != nil {
			cleanup()
			return "", "", nil, err
		}
		repPath := filepath.Join(aux, "green.ndjson")
		if err := writeFile(repPath, report, 0o644); err != nil {
			cleanup()
			return "", "", nil, err
		}
		acceptScript := filepath.Join(aux, "accept.sh")
		if err := writeFile(acceptScript, "#!/bin/sh\ncp '"+repPath+"' \"$KOGEN_ACCEPTANCE_REPORT\"\n", 0o755); err != nil {
			cleanup()
			return "", "", nil, err
		}
		acceptRun = acceptScript
	}

	cfg := &project.Config{
		Checks:     []project.Check{{Name: "gate", Run: checkRun}},
		Acceptance: &project.Acceptance{Run: acceptRun, StepsDir: "features/steps"},
	}
	if err := writeFile(filepath.Join(root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if err := writeFile(filepath.Join(root, project.IntentMDPath(slug)), intentText, 0o644); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if featureText != "" {
		if err := writeFile(filepath.Join(root, project.FeaturePath(slug)), featureText, 0o644); err != nil {
			cleanup()
			return "", "", nil, err
		}
		if err := writeFile(filepath.Join(root, "features/steps/std_steps.js"), "// steps\n", 0o644); err != nil {
			cleanup()
			return "", "", nil, err
		}
	}
	if _, err := runGit(root, gitEnv, "add", "-A"); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if _, err := runGit(root, gitEnv, "commit", "-qm", "fixture"); err != nil {
		cleanup()
		return "", "", nil, err
	}
	head, err := runGit(root, gitEnv, "rev-parse", "HEAD")
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	loadedCfg, err := project.LoadConfig(root)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	baseline, err := project.Baseline(root, slug, loadedCfg)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	if err := project.WriteApproval(root, project.Approval{
		Slug: slug, SHA256: project.Hash(root, baseline), Base: head,
		Approver: "Kogen Driver <driver@example.invalid>", ApprovedAt: "2026-12-26T00:00:00Z",
	}); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if err := seedCreds(home); err != nil {
		cleanup()
		return "", "", nil, err
	}
	return root, home, cleanup, nil
}

func runBuild(root, home, slug string, f *fakeProvider) (int, error, string) {
	env := isolatedEnv("HOME="+home, "KOGEN_PROVIDER_URL="+f.srv.URL, "KOGEN_AUTH_URL="+f.srv.URL)
	s := sys.NewWith(env, root)
	out, errs := &strings.Builder{}, &strings.Builder{}
	s.Stdout, s.Stderr = out, errs
	in := build.Input{
		Deps: build.Deps{
			Client:   &provider.Client{Cache: provider.NewCache(nil), Version: "kogen-driver"},
			Tools:    verify.Tools{},
			Reviewer: stubReviewer{},
		},
		Project: root,
		Slug:    slug,
	}
	exit, err := build.Build(context.Background(), s, in)
	return exit, err, out.String() + errs.String()
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: driver <request-build|recovery|standard-build>")
		os.Exit(2)
	}
	mode := os.Args[1]
	f := newFakeProvider()
	defer f.srv.Close()

	switch mode {
	case "request-build":
		const slug = "req-fixture"
		intentText := "# Update app\n\nSlug: " + slug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nWrite candidate to app.txt.\n\n```go\nfunc helper() {}\n```\n\n```kogen-design-reference\n[{\"file\":\"screen.png\",\"sha256\":\"0123456789abcdef\",\"governs\":\"Whole view\",\"capture\":\"screen.png\"}]\n```\n\n## One-time proofs\n- quoted proof: `exit 42`\n"
		root, home, cleanup, err := setupRepo(slug, intentText, "", true, "test -f app.txt")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer cleanup()
		f.script = []handler{f.writeAppCall()}
		exit, berr, output := runBuild(root, home, slug, f)
		committed, _ := runGit(root, isolatedEnv(), "show", "HEAD:app.txt")
		pkgState := ""
		if raw, rerr := os.ReadFile(filepath.Join(root, ".kogen/local/packages", slug+".json")); rerr == nil {
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				pkgState, _ = doc["package_state"].(string)
			}
		}
		reqs := f.requests()
		var blocks []string
		instr := ""
		if len(reqs) > 0 {
			blocks = openingBlocks(reqs[0])
			instr = requestInstructions(reqs[0])
		}
		errStr := ""
		if berr != nil {
			errStr = berr.Error()
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"exit": exit, "err": errStr, "output": output,
			"committed_app": committed, "package_state": pkgState,
			"opening_blocks": blocks, "instructions": instr, "request_count": len(reqs),
		})

	case "recovery":
		const slug = "req-recovery"
		intentText := "# Update app\n\nSlug: " + slug + "\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nWrite candidate to app.txt.\n"
		root, home, cleanup, err := setupRepo(slug, intentText, "", false, "grep -q candidate app.txt")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer cleanup()
		f.script = []handler{says("one."), says("two."), says("three."), f.writeAppCall()}
		exit, berr, output := runBuild(root, home, slug, f)
		var recoveryTexts []string
		for _, req := range f.requests() {
			b, _ := json.Marshal(requestInput(req))
			s := string(b)
			if strings.Contains(s, "Diff so far:") {
				recoveryTexts = append(recoveryTexts, s)
			}
		}
		errStr := ""
		if berr != nil {
			errStr = berr.Error()
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"exit": exit, "err": errStr, "output": output,
			"recovery_requests": recoveryTexts, "request_count": len(f.requests()),
		})

	case "standard-build":
		const slug = "std-fixture"
		intentText := "# Update app\n\nSlug: " + slug + "\nModel: not applicable — standard fixture\nAcceptance:\n- .kogen/intents/" + slug + "/acceptance.feature\n- features/steps/std_steps.js\n\n## Request\n\nWrite candidate to app.txt.\n"
		featureText := "Feature: Standard\n  Scenario: First\n    Then it passes\n"
		root, home, cleanup, err := setupRepo(slug, intentText, featureText, false, "test -f app.txt")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer cleanup()
		f.script = []handler{f.writeAppCall()}
		exit, berr, output := runBuild(root, home, slug, f)
		reqs := f.requests()
		var blocks []string
		if len(reqs) > 0 {
			blocks = openingBlocks(reqs[0])
		}
		errStr := ""
		if berr != nil {
			errStr = berr.Error()
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"exit": exit, "err": errStr, "output": output,
			"opening_blocks": blocks, "request_count": len(reqs),
		})

	default:
		fmt.Fprintf(os.Stderr, "unknown mode %q\n", mode)
		os.Exit(2)
	}
}
