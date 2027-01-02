//go:build spec

package spec_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KogenAI/kogen-build/build"
	"github.com/KogenAI/kogen-coordinator/durable"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

var (
	specBinaryPath string
	sharedAccept   string
	sharedGreen    string
)

const (
	specSlug    = "fixture"
	specFeature = "Feature: Fixture\n  Scenario: First\n    Given the fixture is available\n    Then the acceptance check passes\n"
	specSteps   = "features/steps/fixture_steps.js"
	p20Item     = "bb13338f-045e-4853-8cc4-90ec80dc8b4f"
	p20ReqSHA   = "ee87cf09b602ba3eec64112ecf8e85bbf1d539864308a2ab542ac467a9202cb4"
)

func setupPrivateEnv() func() {
	private, err := os.MkdirTemp("", "kogen-build-spec-env-")
	if err != nil {
		return func() {}
	}
	bin := filepath.Join(private, "bin")
	if err := os.Mkdir(bin, 0o700); err == nil {
		if out, err := exec.Command("git", "--exec-path").Output(); err == nil {
			prefix := filepath.Dir(filepath.Dir(strings.TrimSpace(string(out))))
			realGit := filepath.Join(prefix, "bin", "git")
			if data, err := os.ReadFile(realGit); err == nil {
				dst := filepath.Join(bin, "git")
				if os.WriteFile(dst, data, 0o700) == nil {
					for _, sub := range []string{"libexec", "share"} {
						_ = os.Symlink(filepath.Join(prefix, sub), filepath.Join(private, sub))
					}
					if check, err := exec.Command(dst, "--exec-path").Output(); err != nil || strings.TrimSpace(string(check)) == "" {
						_ = os.Remove(dst)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(bin, "git")); err != nil {
				quoted := "'" + strings.ReplaceAll(realGit, "'", `'\''`) + "'"
				_ = os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec "+quoted+" \"$@\"\n"), 0o700)
			}
		}
		os.Setenv("PATH", bin+":/usr/bin:/bin:/usr/sbin:/sbin")
	}
	accDir := filepath.Join(private, "accept")
	if err := os.Mkdir(accDir, 0o700); err == nil {
		featureRel := project.FeaturePath(specSlug)
		greenPath := filepath.Join(accDir, "green.ndjson")
		redPath := filepath.Join(accDir, "red.ndjson")
		if gText, err := buildNDJSON(featureRel, specFeature, "PASSED"); err == nil {
			_ = os.WriteFile(greenPath, []byte(gText), 0o644)
			sharedGreen = greenPath
		}
		if rText, err := buildNDJSON(featureRel, specFeature, "FAILED"); err == nil {
			_ = os.WriteFile(redPath, []byte(rText), 0o644)
		}
		acceptPath := filepath.Join(accDir, "accept.sh")
		script := "#!/bin/sh\nif grep -qx red app.txt; then cp '" + redPath + "' \"$KOGEN_ACCEPTANCE_REPORT\"; echo acceptance-red; exit 1; fi\ncp '" + greenPath + "' \"$KOGEN_ACCEPTANCE_REPORT\"\n"
		if os.WriteFile(acceptPath, []byte(script), 0o555) == nil {
			sharedAccept = acceptPath
		}
	}
	return func() { _ = os.RemoveAll(private) }
}

func TestMain(m *testing.M) {
	specBinaryPath = os.Getenv("KOGEN_BUILD_SPEC_BIN")
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") || strings.HasPrefix(k, "KOGEN_") ||
			strings.HasPrefix(k, "OPENAI_") || strings.HasPrefix(k, "ANTHROPIC_") ||
			strings.HasPrefix(k, "GEMINI_") || strings.HasPrefix(k, "CLAUDE_") ||
			strings.HasPrefix(k, "STUDIO_") ||
			k == "EMAIL" || k == "HTTP_PROXY" || k == "HTTPS_PROXY" || k == "ALL_PROXY" ||
			k == "http_proxy" || k == "https_proxy" || k == "all_proxy" {
			os.Unsetenv(k)
		}
	}
	cleanup := setupPrivateEnv()
	home, err := os.MkdirTemp("", "kogen-build-spec-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("KOGEN_PROVIDER_URL", "http://127.0.0.1:9")
	os.Setenv("KOGEN_AUTH_URL", "http://127.0.0.1:9")
	durable.SkipSyncInTests()
	code := m.Run()
	cleanup()
	os.RemoveAll(home)
	os.Exit(code)
}

func isolatedEnv(extra ...string) []string {
	overrides := map[string]bool{}
	for _, kv := range extra {
		if k, _, ok := strings.Cut(kv, "="); ok {
			overrides[k] = true
		}
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") || overrides[k] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, append([]string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}, extra...)...)
}

func physical(t *testing.T, dir string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type obj = map[string]any

func buildNDJSON(feature, text, status string) (string, error) {
	scenarios, err := project.ParseGherkin(text)
	if err != nil {
		return "", err
	}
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
				"testCaseStartedId": prefix + "-started", "testStepId": ts.(obj)["id"], "testStepResult": obj{"status": status},
			}})
		}
		events = append(events, obj{"testCaseFinished": obj{"testCaseStartedId": prefix + "-started", "willBeRetried": false}})
	}
	var lines []string
	for _, ev := range events {
		b, err := core.EncodeJSON(ev)
		if err != nil {
			return "", err
		}
		lines = append(lines, string(b))
	}
	return strings.Join(lines, "\n") + "\n", nil
}

type fakeProvider struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	bodies [][]byte
	script []http.HandlerFunc
	next   int
	ids    atomic.Int64
}

func newFakeProvider(t *testing.T) *fakeProvider {
	f := &fakeProvider{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		var h http.HandlerFunc
		if f.next < len(f.script) {
			h = f.script[f.next]
		}
		f.next++
		f.mu.Unlock()
		if h == nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"script_exhausted","type":"invalid_request_error","message":"no handler"}}`)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProvider) then(h ...http.HandlerFunc) *fakeProvider {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.script = append(f.script, h...)
	return f
}

func (f *fakeProvider) calls(pairs ...any) http.HandlerFunc {
	var items []map[string]any
	for i := 0; i < len(pairs); i += 2 {
		b, _ := json.Marshal(pairs[i+1])
		id := f.ids.Add(1)
		items = append(items, map[string]any{
			"type": "function_call", "id": fmt.Sprintf("fn-%d", id), "call_id": fmt.Sprintf("call-%d", id),
			"name": pairs[i].(string), "arguments": string(b),
		})
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i, it := range items {
			b, _ := core.EncodeJSON(map[string]any{"type": "response.output_item.done", "output_index": i, "item": it})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		}
		done, _ := core.EncodeJSON(map[string]any{
			"type": "response.completed",
			"response": map[string]any{"usage": map[string]any{
				"input_tokens": 1, "input_tokens_details": map[string]any{"cached_tokens": 0},
				"output_tokens": 1, "output_tokens_details": map[string]any{"reasoning_tokens": 0},
			}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", done)
	}
}

func (f *fakeProvider) says(text string) http.HandlerFunc {
	id := f.ids.Add(1)
	item := map[string]any{
		"type":    "message",
		"id":      fmt.Sprintf("msg-%d", id),
		"role":    "assistant",
		"content": []any{map[string]any{"type": "output_text", "text": text}},
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := core.EncodeJSON(map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		done, _ := core.EncodeJSON(map[string]any{
			"type": "response.completed",
			"response": map[string]any{"usage": map[string]any{
				"input_tokens": 1, "input_tokens_details": map[string]any{"cached_tokens": 0},
				"output_tokens": 1, "output_tokens_details": map[string]any{"reasoning_tokens": 0},
			}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", done)
	}
}

func (f *fakeProvider) hang(opened chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		close(opened)
		<-r.Context().Done()
	}
}

func (f *fakeProvider) replace(h ...http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.script = append([]http.HandlerFunc(nil), h...)
	f.next = 0
}

func (f *fakeProvider) rawRequests() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.bodies...)
}

type stubReviewer struct {
	mu      sync.Mutex
	calls   int
	invalid int
	trees   []string
}

func (r *stubReviewer) Review(_ context.Context, b *build.Attempt, pass verify.Pass) (build.Approved, error) {
	r.mu.Lock()
	r.calls++
	if pass.Green {
		r.trees = append(r.trees, pass.Tree)
	}
	inv := r.invalid
	if r.invalid > 0 {
		r.invalid--
	}
	r.mu.Unlock()
	b.Review++
	if inv > 0 {
		b.LastReview = &build.ReviewRecord{N: b.Review, Verdict: "invalid", Findings: []map[string]any{}, Tree: pass.Tree}
		return build.Approved{}, review.InvalidError()
	}
	rec := build.ReviewRecord{N: b.Review, Verdict: "approve", Findings: []map[string]any{}, Tree: pass.Tree}
	b.LastReview = &rec
	_ = b.Track()
	_ = b.Run.Write(review.File(rec.N), map[string]any{"verdict": "approve", "findings": []any{}, "tree": pass.Tree})
	b.Run.Event(map[string]any{"event": "review", "review": rec.N, "pass": pass.N, "tree": pass.Tree, "verdict": "approve", "findings": []any{}})
	return build.Approved{Pass: pass, Review: rec}, nil
}

func (r *stubReviewer) Resume(context.Context, *build.Attempt) (build.Approved, error) {
	return build.Approved{}, core.ResumeRefused("stub reviewer cannot resume")
}

type buildFixture struct {
	t        *testing.T
	root     string
	home     string
	aux      string
	hooks    string
	gitEnv   []string
	prov     *fakeProvider
	reviewer *stubReviewer
}

func newBuildFixture(t *testing.T, mutate ...func(*project.Config)) *buildFixture {
	t.Helper()
	f := &buildFixture{
		t:        t,
		root:     physical(t, t.TempDir()),
		home:     physical(t, t.TempDir()),
		aux:      physical(t, t.TempDir()),
		hooks:    physical(t, t.TempDir()),
		prov:     newFakeProvider(t),
		reviewer: &stubReviewer{},
	}
	f.gitEnv = isolatedEnv()
	f.git("init", "-q", "--initial-branch=main")
	quotedHooks := strings.NewReplacer("\\", "\\\\", `"`, `\"`).Replace(f.hooks)
	cfgFile, err := os.OpenFile(filepath.Join(f.root, ".git", "config"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(cfgFile, "[user]\n\tname = Spec User\n\temail = spec@example.invalid\n[commit]\n\tgpgsign = false\n[core]\n\thooksPath = \"%s\"\n", quotedHooks)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfgFile.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.root, "README.md"), "# Spec fixture README\n", 0o644)
	writeFile(t, filepath.Join(f.root, "app.txt"), "baseline\n", 0o644)
	writeFile(t, filepath.Join(f.root, ".gitignore"), ".kogen/local/\n", 0o644)

	featureRel := project.FeaturePath(specSlug)
	cfg := &project.Config{Acceptance: &project.Acceptance{Run: sharedAccept, StepsDir: "features/steps"}}
	for _, m := range mutate {
		m(cfg)
	}
	writeFile(t, filepath.Join(f.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
	f.git("add", "README.md", "app.txt", ".gitignore", ".kogen/project.yaml")
	f.git("commit", "-qm", "baseline")

	intentText := "# Update fixture\n\nSlug: " + specSlug + "\nModel: not applicable — fixture\n\nAcceptance:\n- " + featureRel + "\n- " + specSteps + "\n\n## Tests\n- fixture stays green\n"
	writeFile(t, filepath.Join(f.root, project.IntentMDPath(specSlug)), intentText, 0o644)
	writeFile(t, filepath.Join(f.root, featureRel), specFeature, 0o644)
	writeFile(t, filepath.Join(f.root, specSteps), "// steps\n", 0o644)
	f.approve(specSlug)
	f.seedCreds()
	return f
}

func (f *buildFixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.root
	cmd.Env = f.gitEnv
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *buildFixture) head() string { return f.git("rev-parse", "HEAD") }

func (f *buildFixture) strippedTree(tree, slug string) string {
	f.t.Helper()
	index := filepath.Join(f.t.TempDir(), "index")
	env := append(append([]string{}, f.gitEnv...), "GIT_INDEX_FILE="+index)
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = f.root
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			f.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("read-tree", tree)
	run("rm", "-r", "--cached", "--ignore-unmatch", "--", ".kogen/intents/"+slug)
	return run("write-tree")
}

func (f *buildFixture) approve(slug string, allowed ...project.ProtectedEdit) {
	f.t.Helper()
	cfg, err := project.LoadConfig(f.root)
	if err != nil {
		f.t.Fatal(err)
	}
	baseline, err := project.Baseline(f.root, slug, cfg)
	if err != nil {
		f.t.Fatal(err)
	}
	err = project.WriteApproval(f.root, project.Approval{
		Slug:             slug,
		SHA256:           project.Hash(f.root, baseline),
		Base:             f.head(),
		Approver:         "Spec User <spec@example.invalid>",
		ApprovedAt:       "2026-12-26T00:00:00Z",
		AllowedProtected: allowed,
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *buildFixture) seedCreds() {
	f.t.Helper()
	dir := filepath.Join(f.home, ".kogen", "credentials")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	_ = os.Chmod(filepath.Join(f.home, ".kogen"), 0o700)
	b, _ := json.Marshal(map[string]any{
		"client_id": "oaiapp_fake", "access_token": "fake-access", "refresh_token": "fake-refresh",
		"expires_at": time.Now().Unix() + 86400, "scope": "openid", "email": "spec@example.invalid",
	})
	writeFile(f.t, filepath.Join(dir, "chatgpt.json"), string(b), 0o600)
}

func (f *buildFixture) session() (*sys.Session, *strings.Builder, *strings.Builder) {
	env := isolatedEnv("HOME="+f.home, "KOGEN_PROVIDER_URL="+f.prov.srv.URL, "KOGEN_AUTH_URL="+f.prov.srv.URL)
	s := sys.NewWith(env, f.root)
	out, errs := &strings.Builder{}, &strings.Builder{}
	s.Stdout, s.Stderr = out, errs
	return s, out, errs
}

func (f *buildFixture) deps(outcome *build.Outcome) build.Deps {
	return build.Deps{
		Client:       &provider.Client{Cache: provider.NewCache(nil), Version: "kogen-build-spec"},
		Tools:        verify.Tools{},
		Reviewer:     f.reviewer,
		Outcome:      outcome,
		KogenVersion: "spec",
	}
}

func (f *buildFixture) runBuild(slug string, mutate ...func(*build.Input)) (int, *build.Outcome, string, error) {
	f.t.Helper()
	s, out, _ := f.session()
	outcome := &build.Outcome{}
	in := build.Input{Deps: f.deps(outcome), Project: f.root, Slug: slug}
	for _, m := range mutate {
		m(&in)
	}
	exit, err := build.Build(context.Background(), s, in)
	return exit, outcome, out.String(), err
}

func (f *buildFixture) runResume(id string, mutate ...func(*build.ResumeInput)) (int, *build.Outcome, string, error) {
	f.t.Helper()
	s, out, _ := f.session()
	outcome := &build.Outcome{}
	in := build.ResumeInput{Deps: f.deps(outcome), Project: f.root, ID: id}
	for _, m := range mutate {
		m(&in)
	}
	exit, err := build.Resume(context.Background(), s, in)
	return exit, outcome, out.String(), err
}

func (f *buildFixture) runIDs() []string {
	entries, err := os.ReadDir(filepath.Join(f.root, ".kogen/local/runs"))
	if err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		ids = append(ids, e.Name())
	}
	return ids
}

func (f *buildFixture) hook(name, script string) {
	writeFile(f.t, filepath.Join(f.hooks, name), "#!/bin/sh\n"+script, 0o755)
}

func countGitObjects(t *testing.T, root string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(filepath.Join(root, ".git", "objects"), func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func runCLI(t *testing.T, bin string, extraEnv []string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = isolatedEnv(extraEnv...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("exec %s: %v", bin, err)
		}
	}
	if stdout := strings.TrimSpace(out.String()); !strings.HasPrefix(stdout, "{") || !json.Valid([]byte(stdout)) {
		t.Fatalf("%v: stdout is not one JSON envelope: %q", args, stdout)
	}
	return code, out.String(), errBuf.String()
}

type fakeExtBuilder struct {
	t      *testing.T
	rounds []func(in executor.Input, emit executor.Sink) executor.RoundResult
	idx    int
	emit   executor.Sink
	inputs []string
	starts int
}

func (x *fakeExtBuilder) Describe() executor.Descriptor {
	return executor.Descriptor{
		Name:             "claude-code",
		Contract:         "kogen.executor/v2",
		Version:          "1.0.0",
		Capabilities:     executor.Capabilities{Images: true, MaxRounds: 8},
		RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleBuild: {Images: true}},
	}
}

func (x *fakeExtBuilder) Start(_ context.Context, _ executor.Task, emit executor.Sink) (executor.Session, error) {
	x.starts++
	x.emit = emit
	return &fakeExtSession{x: x}, nil
}

type fakeExtSession struct{ x *fakeExtBuilder }

func (s *fakeExtSession) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleBuild, Executor: "claude-code", Version: "1.0.0", SessionID: "ext-b-1"}
}

func (s *fakeExtSession) Close() error { return nil }

func (s *fakeExtSession) Round(_ context.Context, in executor.Input) (executor.RoundResult, error) {
	if s.x.idx >= len(s.x.rounds) {
		s.x.t.Fatalf("no external builder round left at %d", s.x.idx)
	}
	fn := s.x.rounds[s.x.idx]
	s.x.idx++
	res := fn(in, s.x.emit)
	res.Handle = s.Handle()
	return res, nil
}

type buildWorld struct {
	fx      *buildFixture
	fx2     *buildFixture
	checks  map[string]any
	bin     string
	runID   string
	p20Root string
	p20Ev   string
	p20Arch string
	p20Head string
}

func makeStoppedBuilder(t *testing.T) (*buildFixture, string) {
	t.Helper()
	fx := newBuildFixture(t, func(cfg *project.Config) {
		cfg.Checks = []project.Check{{Name: "ok", Run: "true"}}
	})
	opened := make(chan struct{})
	fx.prov.then(
		fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
		fx.prov.hang(opened),
	)
	s, _, _ := fx.session()
	outcome := &build.Outcome{}
	in := build.Input{Deps: fx.deps(outcome), Project: fx.root, Slug: specSlug}
	var exit int
	done := make(chan struct{})
	go func() {
		exit, _ = build.Build(s.Context(), s, in)
		close(done)
	}()
	select {
	case <-opened:
	case <-done:
		t.Fatalf("expected interrupted build, ended early with exit=%d outcome=%+v", exit, outcome)
	}
	s.Interrupt("SIGINT")
	<-done
	if exit != 130 {
		t.Fatalf("expected interrupted build (exit 130), got exit=%d outcome=%+v", exit, outcome)
	}
	ids := fx.runIDs()
	if len(ids) != 1 {
		t.Fatalf("expected 1 run, got %v", ids)
	}
	resBytes, err := os.ReadFile(filepath.Join(fx.root, ".kogen/local/runs", ids[0], "result.json"))
	if err != nil || !strings.Contains(string(resBytes), `"outcome":"interrupted"`) {
		t.Fatalf("expected interrupted result.json, err=%v body=%s", err, resBytes)
	}
	return fx, ids[0]
}

func makeCommitFailed(t *testing.T) (*buildFixture, string) {
	t.Helper()
	fx := newBuildFixture(t)
	fx.hook("pre-commit", "exit 1\n")
	fx.prov.then(fx.prov.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
	))
	exit, outcome, _, _ := fx.runBuild(specSlug)
	if exit == 0 || outcome.Error == nil || outcome.Error.Reason != "commit_failed" {
		t.Fatalf("expected commit_failed, got exit=%d outcome=%+v", exit, outcome)
	}
	_ = os.Remove(filepath.Join(fx.hooks, "pre-commit"))
	ids := fx.runIDs()
	if len(ids) != 1 {
		t.Fatalf("expected 1 run, got %v", ids)
	}
	return fx, ids[0]
}

func makeNoProgressBuild(t *testing.T) (*buildFixture, string) {
	t.Helper()
	fx := newBuildFixture(t)
	fx.prov.then(fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}))
	for range 12 {
		fx.prov.then(fx.prov.says("Still red, no edits."))
	}
	exit, outcome, _, _ := fx.runBuild(specSlug)
	if exit == 0 || outcome.Error == nil || outcome.Error.Reason != "no_progress" {
		t.Fatalf("expected no_progress, got exit=%d outcome=%+v", exit, outcome)
	}
	ids := fx.runIDs()
	if len(ids) != 1 {
		t.Fatalf("expected 1 run, got %v", ids)
	}
	return fx, ids[0]
}

func advanceBranchWithoutCheckout(t *testing.T, fx *buildFixture, start, rel, content string) string {
	t.Helper()
	idx := filepath.Join(physical(t, t.TempDir()), "index")
	tmpEnv := append(append([]string{}, fx.gitEnv...), "GIT_INDEX_FILE="+idx)
	runGit := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = fx.root
		cmd.Env = tmpEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	blob := func(data string) string {
		cmd := exec.Command("git", "hash-object", "-w", "--stdin")
		cmd.Dir = fx.root
		cmd.Env = tmpEnv
		cmd.Stdin = strings.NewReader(data)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("hash-object: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("read-tree", start)
	h := blob(content)
	runGit("update-index", "--add", "--cacheinfo", "100644,"+h+","+rel)
	tree := runGit("write-tree")
	dest := runGit("commit-tree", tree, "-p", start, "-m", "Advance main independently")
	fx.git("update-ref", "refs/heads/main", dest, start)
	return dest
}

func pngBytes(t *testing.T, size int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func snapshotCheckout(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == ".git" {
			return filepath.SkipDir
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			files[rel] = "dir"
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = "file:" + shaHex(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func makeP20Fixture(t *testing.T) (checkout, evPath, archPath, head string, evObj map[string]any) {
	t.Helper()
	base := physical(t, t.TempDir())
	checkout = filepath.Join(base, "checkout")
	if err := os.Mkdir(checkout, 0o700); err != nil {
		t.Fatal(err)
	}
	gitCmd := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", checkout, "-c", "user.name=Spec", "-c", "user.email=spec@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = isolatedEnv()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitCmd("init", "-q", "-b", "main")
	gitCmd("commit", "-q", "--allow-empty", "-m", "baseline")
	head = gitCmd("rev-parse", "HEAD")

	rcptBody := []byte("{\"receipt\":1}\n")
	rcptPath := filepath.Join(base, "prior-receipt.json")
	writeFile(t, rcptPath, string(rcptBody), 0o600)
	evObj = map[string]any{
		"queue_item":      map[string]any{"id": p20Item, "version": 18},
		"obligation":      "Problem20",
		"owner":           "fleet",
		"request":         map[string]any{"document": "queue-request-" + p20Item, "revision": 3, "sha256": p20ReqSHA},
		"current_request": map[string]any{"revision": 3, "sha256": p20ReqSHA},
		"baseline":        map[string]any{"head": head},
		"prior": map[string]any{
			"attempts": []string{"att-old-1"},
			"builds": []any{map[string]any{
				"id": "bld-old-1", "receipt_sha256": strings.Repeat("a", 64),
				"candidate_tree": strings.Repeat("b", 40), "path": rcptPath, "copy_sha256": shaHex(rcptBody),
			}},
			"spend": map[string]any{"units": 7},
		},
		"effects": map[string]any{"publication": "none", "external": "none"},
		"owners":  []any{},
		"custody": map[string]any{"generation": "gen-old", "revoked": true},
		"claims":  map[string]any{},
	}
	evPath = filepath.Join(base, "evidence.json")
	b, _ := json.Marshal(evObj)
	writeFile(t, evPath, string(b), 0o600)
	archPath = filepath.Join(base, "archive")
	return checkout, evPath, archPath, head, evObj
}

func makeBindings() []stepBinding {
	return []stepBinding{
		{
			re: regexp.MustCompile(`^a fresh kogen-build repository with an approved Intent$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.fx = newBuildFixture(t)
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^build\.Build is invoked for an unapproved Intent, a post-approval edited Intent, a dirty working tree, a missing acceptance feature without one-time proofs, and a checkout without Git commit identity$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				runCase := func(name string, setup func(*buildFixture)) {
					fx := newBuildFixture(t)
					head0 := fx.head()
					setup(fx)
					exit, outcome, _, err := fx.runBuild(specSlug)
					w.checks[name] = []any{exit, outcome.Error, err, len(fx.runIDs()), fx.head() == head0}
				}
				runCase("unapproved", func(fx *buildFixture) {
					_ = os.Remove(project.ApprovalPath(fx.root, specSlug))
				})
				runCase("edited", func(fx *buildFixture) {
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), "# Changed\n\nSlug: fixture\nModel: not applicable — changed\n", 0o644)
				})
				runCase("dirty", func(fx *buildFixture) {
					writeFile(t, filepath.Join(fx.root, "app.txt"), "uncommitted\n", 0o644)
				})
				runCase("missing_acceptance", func(fx *buildFixture) {
					_ = os.Remove(filepath.Join(fx.root, project.FeaturePath(specSlug)))
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), "# No feature\n\nSlug: fixture\nModel: not applicable — x\n\nAcceptance:\n", 0o644)
					fx.approve(specSlug)
				})
				runCase("no_identity", func(fx *buildFixture) {
					fx.git("config", "--unset", "user.name")
					fx.git("config", "--unset", "user.email")
				})
			},
		},
		{
			re: regexp.MustCompile(`^every pre-run refusal returns its expected exit code and structured error class/reason without creating any run directory or moving HEAD$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				want := map[string]struct {
					exit          int
					class, reason string
				}{
					"unapproved":         {5, "intent", "not_approved"},
					"edited":             {1, "intent", "changed_since_approval"},
					"dirty":              {5, "environment", "dirty_tree"},
					"missing_acceptance": {1, "intent", "missing_acceptance"},
					"no_identity":        {3, "environment", "git_identity_missing"},
				}
				for name, exp := range want {
					r := w.checks[name].([]any)
					exit := r[0].(int)
					se := r[1].(*sys.Error)
					runs := r[3].(int)
					sameHead := r[4].(bool)
					if exit != exp.exit || se == nil || se.Class != exp.class || se.Reason != exp.reason || runs != 0 || !sameHead {
						t.Fatalf("%s: exit=%d err=%+v runs=%d sameHead=%v want=%+v", name, exit, se, runs, sameHead, exp)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^the native builder edits "([^"]+)" and finishes, checks pass, and independent review approves$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.checks["head0"] = w.fx.head()
				w.fx.prov.then(w.fx.prov.calls(
					"write_file", map[string]any{"path": m[1], "content": "landed-value\n"},
				))
				exit, outcome, _, err := w.fx.runBuild(specSlug)
				w.checks["land"] = []any{exit, outcome, err}
			},
		},
		{
			re: regexp.MustCompile(`^Build exits 0, advances HEAD by one commit containing the edit, and removes the approval file$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["land"].([]any)
				if r[0].(int) != 0 || r[2] != nil {
					t.Fatalf("land failed: exit=%d err=%v outcome=%+v", r[0], r[2], r[1])
				}
				head1 := w.fx.head()
				if head1 == w.checks["head0"].(string) || w.fx.git("rev-parse", "HEAD^") != w.checks["head0"].(string) {
					t.Fatalf("HEAD did not advance by one commit: %s -> %s", w.checks["head0"], head1)
				}
				if got := w.fx.git("show", "HEAD:app.txt"); got != "landed-value" {
					t.Fatalf("committed app.txt=%q", got)
				}
				if w.fx.reviewer.calls != 1 {
					t.Fatalf("expected 1 review call, got %d", w.fx.reviewer.calls)
				}
				if tree := w.fx.git("rev-parse", "HEAD^{tree}"); len(w.fx.reviewer.trees) != 1 || w.fx.strippedTree(w.fx.reviewer.trees[0], specSlug) != tree {
					t.Fatalf("committed tree %s is not the stripped reviewed green tree %v", tree, w.fx.reviewer.trees)
				}
				if _, err := os.Stat(project.ApprovalPath(w.fx.root, specSlug)); !os.IsNotExist(err) {
					t.Fatalf("approval file still exists: %v", err)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a second approved Intent makes no tree change from HEAD$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx2 := newBuildFixture(t)
				fx2.git("add", "--", ".", ":(exclude).kogen/intents/"+specSlug)
				fx2.git("commit", "-qm", "commit non-intent files")
				fx2.approve(specSlug)
				head0 := fx2.head()
				fx2.prov.then(fx2.prov.says("Already present."))
				exit, outcome, out, err := fx2.runBuild(specSlug)
				w.checks["already_head"] = head0[:7]
				w.checks["already"] = []any{exit, outcome, out, err, fx2.head() == head0}
			},
		},
		{
			re: regexp.MustCompile(`^Build exits 0 without advancing HEAD$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["already"].([]any)
				if r[0].(int) != 0 || r[3] != nil || !r[4].(bool) || !strings.Contains(r[2].(string), w.checks["already_head"].(string)) {
					t.Fatalf("already_present failed: exit=%d err=%v sameHead=%v out=%q", r[0], r[3], r[4], r[2])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a fresh kogen-build repository with a request Intent without acceptance\.feature and an ordinary Intent repository$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.fx = newBuildFixture(t)
				featureRel := project.FeaturePath(specSlug)
				greenPath := filepath.Join(w.fx.aux, "req-green.ndjson")
				redPath := filepath.Join(w.fx.aux, "req-red.ndjson")
				reqFeature := "# model: none — stateless file update\n" + specFeature
				gText, err := buildNDJSON(featureRel, reqFeature, "PASSED")
				if err != nil {
					t.Fatal(err)
				}
				rText, err := buildNDJSON(featureRel, reqFeature, "FAILED")
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, greenPath, gText, 0o644)
				writeFile(t, redPath, rText, 0o644)
				acceptPath := filepath.Join(w.fx.aux, "req-accept.sh")
				writeFile(t, acceptPath, "#!/bin/sh\nif grep -qx req-done app.txt; then cp '"+greenPath+"' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 0; fi\ncp '"+redPath+"' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 1\n", 0o555)
				cfg, _ := project.LoadConfig(w.fx.root)
				cfg.Acceptance.Run = acceptPath
				writeFile(t, filepath.Join(w.fx.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
				w.fx.git("add", ".kogen/project.yaml")
				w.fx.git("commit", "-qm", "request accept script")
				_ = os.Remove(filepath.Join(w.fx.root, featureRel))
				_ = os.Remove(filepath.Join(w.fx.root, specSteps))
				reqIntent := "# Short request\n\nSlug: " + specSlug + "\nModel: not applicable — the request is the whole contract\n\n## Request\nUpdate app.txt.\n"
				writeFile(t, filepath.Join(w.fx.root, project.IntentMDPath(specSlug)), reqIntent, 0o644)
				w.fx.approve(specSlug)

				w.fx2 = newBuildFixture(t)
				w.checks = map[string]any{"reqFeature": reqFeature}
			},
		},
		{
			re: regexp.MustCompile(`^both Builds run their opening builder request$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				reqFeature := w.checks["reqFeature"].(string)
				w.fx.prov.then(
					w.fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "req-done\n"}, "write_file", map[string]any{"path": "spec/features/app.feature", "content": specFeature}),
					w.fx.prov.calls("write_file", map[string]any{"path": project.FeaturePath(specSlug), "content": reqFeature}),
				)
				exit1, _, _, err1 := w.fx.runBuild(specSlug)
				w.fx2.prov.then(w.fx2.prov.calls(
					"write_file", map[string]any{"path": "app.txt", "content": "ord-done\n"},
				))
				exit2, _, _, err2 := w.fx2.runBuild(specSlug)
				reqRaw, ordRaw := "", ""
				if rs := w.fx.prov.rawRequests(); len(rs) > 0 {
					reqRaw = string(rs[0])
				}
				if rs := w.fx2.prov.rawRequests(); len(rs) > 0 {
					ordRaw = string(rs[0])
				}
				w.checks["req"] = []any{exit1, err1, reqRaw}
				w.checks["ord"] = []any{exit2, err2, ordRaw}
			},
		},
		{
			re: regexp.MustCompile(`^the request Intent Build lands with builder-written acceptance\.feature, neither opening brief includes README, testing rules, or a file index, and only the ordinary Intent brief includes its acceptance feature$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				rReq := w.checks["req"].([]any)
				rOrd := w.checks["ord"].([]any)
				if rReq[0].(int) != 0 || rReq[1] != nil || rOrd[0].(int) != 0 || rOrd[1] != nil {
					t.Fatalf("req=(%d,%v) ord=(%d,%v)", rReq[0], rReq[1], rOrd[0], rOrd[1])
				}
				if got := w.fx.git("show", "HEAD:app.txt"); got != "req-done" {
					t.Fatalf("request Intent did not land edit: %q", got)
				}
				if got, err := os.ReadFile(filepath.Join(w.fx.root, project.FeaturePath(specSlug))); err != nil || !strings.Contains(string(got), "Scenario:") {
					t.Fatalf("request Intent did not keep acceptance.feature on disk: %v %q", err, got)
				}
				if files := w.fx.git("ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(files, ".kogen/intents/"+specSlug+"/") {
					t.Fatalf("HEAD committed intent files: %s", files)
				}
				header := "# Near request\n\nSlug: " + specSlug + "\n"
				model := "Model: not applicable — the request is the whole contract\n"
				for name, text := range map[string]string{
					"model line after a heading": header + "\n## Request\nUpdate app.txt.\n\n" + model,
					"no Request section":         header + model + "\n## Notes\nUpdate app.txt.\n",
				} {
					fx := newBuildFixture(t)
					_ = os.Remove(filepath.Join(fx.root, project.FeaturePath(specSlug)))
					_ = os.Remove(filepath.Join(fx.root, specSteps))
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), text, 0o644)
					fx.approve(specSlug)
					_, outcome, _, _ := fx.runBuild(specSlug)
					if outcome.Error == nil || outcome.Error.Reason != "missing_acceptance" || len(fx.runIDs()) != 0 {
						t.Fatalf("%s was treated as a request Intent: %+v", name, outcome.Error)
					}
				}
				reqBody, ordBody := rReq[2].(string), rOrd[2].(string)
				for _, absent := range []string{"# Project instructions (README.md)", "# Testing rules (docs/testing-rules.md)", "# Files"} {
					if strings.Contains(reqBody, absent) {
						t.Fatalf("request Intent brief unexpectedly contained %q", absent)
					}
					if strings.Contains(ordBody, absent) {
						t.Fatalf("ordinary Intent brief unexpectedly contained %q", absent)
					}
				}
				if strings.Contains(reqBody, "# Acceptance feature") || !strings.Contains(ordBody, "# Acceptance feature") {
					t.Fatalf("only the ordinary Intent brief carries the acceptance feature")
				}
			},
		},
		{
			re: regexp.MustCompile(`^fresh kogen-build repositories for an observable change, an unobservable change and an unused step file$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				request := func() *buildFixture {
					fx := newBuildFixture(t)
					_ = os.Remove(filepath.Join(fx.root, project.FeaturePath(specSlug)))
					_ = os.Remove(filepath.Join(fx.root, specSteps))
					report := filepath.Join(fx.aux, "green.ndjson")
					red := filepath.Join(fx.aux, "red.ndjson")
					for path, status := range map[string]string{report: "PASSED", red: "FAILED"} {
						text, err := buildNDJSON(project.FeaturePath(specSlug), "# model: none — stateless file update\n"+specFeature, status)
						if err != nil {
							t.Fatal(err)
						}
						writeFile(t, path, text, 0o644)
					}
					cfg, err := project.LoadConfig(fx.root)
					if err != nil {
						t.Fatal(err)
					}
					cfg.Acceptance.Run = "if grep -qx req-done app.txt; then cp '" + report + "' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 0; fi; cp '" + red + "' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 1"
					writeFile(t, filepath.Join(fx.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
					fx.git("add", ".kogen/project.yaml")
					fx.git("commit", "-qm", "request accept command")
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), "# Short request\n\nSlug: "+specSlug+"\nModel: not applicable — the request is the whole contract\n\n## Request\nUpdate app.txt.\n", 0o644)
					fx.approve(specSlug)
					return fx
				}
				w.fx, w.fx2 = request(), request()
				unused := newBuildFixture(t)
				report := filepath.Join(unused.aux, "unused.ndjson")
				text, err := buildNDJSON(project.FeaturePath(specSlug), specFeature, "PASSED")
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, report, text+`{"stepDefinition":{"id":"orphan","sourceReference":{"uri":"`+specSteps+`"}}}`+"\n", 0o644)
				cfg, err := project.LoadConfig(unused.root)
				if err != nil {
					t.Fatal(err)
				}
				cfg.Acceptance.Run = "cp '" + report + "' \"$KOGEN_ACCEPTANCE_REPORT\""
				writeFile(t, filepath.Join(unused.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
				unused.git("add", ".kogen/project.yaml")
				unused.git("commit", "-qm", "report naming a step definition")
				unused.approve(specSlug)
				w.checks = map[string]any{"unused": unused}
			},
		},
		{
			re: regexp.MustCompile(`^each Build runs$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				run := func(fx *buildFixture) []any {
					exit, _, out, err := fx.runBuild(specSlug)
					return []any{exit, out, err}
				}
				app := map[string]any{"path": "app.txt", "content": "req-done\n"}
				w.fx.prov.then(
					w.fx.prov.calls("write_file", app, "write_file", map[string]any{"path": project.FeaturePath(specSlug), "content": "# model: none — stateless file update\n" + specFeature}),
					w.fx.prov.calls("finish", map[string]any{"summary": "done"}),
					w.fx.prov.calls("write_file", map[string]any{"path": "spec/features/app.feature", "content": specFeature}),
					w.fx.prov.calls("finish", map[string]any{"summary": "done"}),
				)
				w.checks["observable"] = run(w.fx)
				w.fx2.prov.then(w.fx2.prov.calls("write_file", app, "write_file", map[string]any{"path": project.FeaturePath(specSlug), "content": "# no observable change: moved a version pin\n"}))
				w.checks["unobservable"] = run(w.fx2)
				unused := w.checks["unused"].(*buildFixture)
				unused.prov.then(unused.prov.calls("write_file", app))
				w.checks["unusedStart"] = unused.head()
				w.checks["refused"] = run(unused)
			},
		},
		{
			re: regexp.MustCompile(`^the observable change lands with a spec feature only after Build asks for it, the unobservable change lands with its reason, and the unused step file is named and not committed$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				observable, unobservable, refused := w.checks["observable"].([]any), w.checks["unobservable"].([]any), w.checks["refused"].([]any)
				asked := false
				for _, raw := range w.fx.prov.rawRequests() {
					asked = asked || strings.Contains(string(raw), "no lasting scenario")
				}
				files := w.fx.git("ls-tree", "-r", "--name-only", "HEAD")
				if observable[0].(int) != 0 || !asked || !strings.Contains(files, "spec/features/app.feature") || strings.Contains(files, ".kogen/intents/") {
					t.Fatalf("observable: exit=%v asked=%v files=%s\n%s", observable[0], asked, files, observable[1])
				}
				files = w.fx2.git("ls-tree", "-r", "--name-only", "HEAD")
				if unobservable[0].(int) != 0 || !strings.Contains(unobservable[1].(string), "no observable change: moved a version pin") || strings.Contains(files, "spec/") {
					t.Fatalf("unobservable: exit=%v files=%s\n%s", unobservable[0], files, unobservable[1])
				}
				unused := w.checks["unused"].(*buildFixture)
				named := false
				for _, raw := range unused.prov.rawRequests() {
					named = named || strings.Contains(string(raw), "no feature file in the repository uses: "+specSteps)
				}
				if refused[0].(int) == 0 || !named || unused.head() != w.checks["unusedStart"].(string) {
					t.Fatalf("unused: exit=%v named=%v\n%s", refused[0], named, refused[1])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a fresh kogen-build repository with a request Intent naming a proven patch file in the checkout$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^Build runs for the named tree and for a different tree$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				for name, wrong := range map[string]bool{"named": false, "other": true} {
					fx := newBuildFixture(t)
					fx.git("add", specSteps)
					fx.git("commit", "-qm", "steps")
					start := fx.git("rev-parse", "HEAD")
					writeFile(t, filepath.Join(fx.root, "app.txt"), "proven\n", 0o644)
					fx.git("add", "app.txt")
					tree := fx.git("write-tree")
					patch := fx.git("diff", "--binary", "--cached") + "\n"
					fx.git("reset", "-q", "--hard", start)
					writeFile(t, filepath.Join(fx.root, "change.patch"), patch, 0o644)
					if wrong {
						tree = strings.Repeat("0", len(tree))
					}
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), "# Proven change\n\nSlug: "+specSlug+"\nModel: not applicable — the request is the whole contract\nAcceptance:\n- "+project.FeaturePath(specSlug)+"\n- "+specSteps+"\n\n## Request\n\n```kogen-commit\nchange.patch "+tree+"\n```\n", 0o644)
					fx.approve(specSlug)
					w.checks[name] = fx
				}
			},
		},
		{
			re: regexp.MustCompile(`^the named tree lands as one commit without the patch file and removes it with no builder request while the other stops as candidate/proven_tree without a run$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				named, other := w.checks["named"].(*buildFixture), w.checks["other"].(*buildFixture)
				exit, outcome, _, err := named.runBuild(specSlug)
				if exit != 0 || err != nil || outcome.Error != nil {
					t.Fatalf("named: exit %d err %v %+v", exit, err, outcome.Error)
				}
				if got := named.git("show", "HEAD:app.txt"); got != "proven" || len(named.prov.rawRequests()) != 0 {
					t.Fatalf("named landed %q after %d requests", got, len(named.prov.rawRequests()))
				}
				if files := named.git("ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(files, "change.patch") {
					t.Fatalf("named committed change.patch: %s", files)
				}
				if _, err := os.Stat(filepath.Join(named.root, "change.patch")); !os.IsNotExist(err) {
					t.Fatalf("named kept change.patch after landing: %v", err)
				}
				_, outcome, _, _ = other.runBuild(specSlug)
				if outcome.Error == nil || outcome.Error.Reason != "proven_tree" || len(other.runIDs()) != 0 {
					t.Fatalf("other: %+v", outcome.Error)
				}
				if _, err := os.Stat(filepath.Join(other.root, "change.patch")); err != nil {
					t.Fatalf("other removed change.patch on refusal: %v", err)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a fresh kogen-build repository with an earlier Intent owning "([^"]+)"$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.checks = map[string]any{"histFile": m[1]}
			},
		},
		{
			re: regexp.MustCompile(`^a shell call edits an approved baseline file once, then edits it a second time$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx := newBuildFixture(t)
				head0 := fx.head()
				fx.prov.then(
					fx.prov.calls(
						"write_file", map[string]any{"path": "app.txt", "content": "red\n"},
						"shell", map[string]any{"command": "echo tamper1 >> " + specSteps},
					),
					fx.prov.calls("shell", map[string]any{"command": "echo tamper2 >> " + specSteps}),
				)
				exit, outcome, _, _ := fx.runBuild(specSlug)
				diskAfter, _ := os.ReadFile(filepath.Join(fx.root, specSteps))
				w.checks["baseline_exit"] = exit
				w.checks["baseline_err"] = outcome.Error
				w.checks["baseline_reqs"] = fx.prov.rawRequests()
				w.checks["baseline_same_head"] = fx.head() == head0
				w.checks["baseline_disk"] = string(diskAfter)
			},
		},
		{
			re: regexp.MustCompile(`^the first edit is auto-restored and warned, and the second stops the Build as candidate/baseline_changed without committing$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				se := w.checks["baseline_err"].(*sys.Error)
				reqs := w.checks["baseline_reqs"].([][]byte)
				if w.checks["baseline_exit"].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "baseline_changed" || !w.checks["baseline_same_head"].(bool) {
					t.Fatalf("expected candidate/baseline_changed without commit, got exit=%d err=%+v sameHead=%v", w.checks["baseline_exit"], se, w.checks["baseline_same_head"])
				}
				if w.checks["baseline_disk"].(string) != "// steps\ntamper2\n" {
					t.Fatalf("first baseline edit was not restored to the approved bytes before the second edit: %q", w.checks["baseline_disk"])
				}
				if len(reqs) != 2 || !strings.Contains(toolOutputs(t, reqs[1]), specSteps) {
					t.Fatalf("expected auto-restore warning naming %s after first edit; reqs=%d", specSteps, len(reqs))
				}
			},
		},
		{
			re: regexp.MustCompile(`^a Build edits the earlier Intent's tracked file versus deletes it under an explicit retirement sentence$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				histFile := w.checks["histFile"].(string)
				setupHist := func(retire bool) *buildFixture {
					fx := newBuildFixture(t)
					writeFile(t, filepath.Join(fx.root, ".kogen/intents/old/intent.md"), "# Old\n\nSlug: old\nModel: not applicable — old\nAcceptance:\n- "+histFile+"\n", 0o644)
					writeFile(t, filepath.Join(fx.root, histFile), "// old steps\n", 0o644)
					fx.git("add", ".kogen/intents/old/intent.md", histFile)
					fx.git("commit", "-qm", "add old intent")
					if retire {
						cur, _ := os.ReadFile(filepath.Join(fx.root, project.IntentMDPath(specSlug)))
						writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), string(cur)+"\nThis change retires "+histFile+".\n", 0o644)
					}
					fx.approve(specSlug)
					return fx
				}
				fxEdit := setupHist(false)
				hEdit0 := fxEdit.head()
				fxEdit.prov.then(fxEdit.prov.calls("shell", map[string]any{"command": "printf '// tampered\\n' > " + histFile}))
				e1, o1, _, _ := fxEdit.runBuild(specSlug)
				w.checks["hist_edit"] = []any{e1, o1.Error, fxEdit.head() == hEdit0}

				fxRetEdit := setupHist(true)
				hRetEdit0 := fxRetEdit.head()
				fxRetEdit.prov.then(fxRetEdit.prov.calls("shell", map[string]any{"command": "printf '// edited retired\\n' > " + histFile}))
				e2, o2, _, _ := fxRetEdit.runBuild(specSlug)
				w.checks["hist_ret_edit"] = []any{e2, o2.Error, fxRetEdit.head() == hRetEdit0}

				fxRetDel := setupHist(true)
				fxRetDel.prov.then(fxRetDel.prov.calls("shell", map[string]any{"command": "rm " + histFile}))
				e3, o3, _, _ := fxRetDel.runBuild(specSlug)
				_, goneErr := os.Stat(filepath.Join(fxRetDel.root, histFile))
				w.checks["hist_ret_del"] = []any{e3, o3.Error, os.IsNotExist(goneErr)}
			},
		},
		{
			re: regexp.MustCompile(`^editing stops commit as candidate/history_changed, editing a retired file also stops as candidate/history_changed, and deleting the retired file lands$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				for _, k := range []string{"hist_edit", "hist_ret_edit"} {
					r := w.checks[k].([]any)
					se := r[1].(*sys.Error)
					if r[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "history_changed" || !r[2].(bool) {
						t.Fatalf("%s expected candidate/history_changed without commit, got exit=%d err=%+v sameHead=%v", k, r[0], se, r[2])
					}
				}
				histFile := w.checks["histFile"].(string)
				sentence := "This change retires " + histFile + "."
				for name, text := range map[string]string{
					"inside a longer sentence": "Never claim: " + sentence,
					"followed by more text":    sentence + " Only if the owner agrees.",
					"negated":                  "This change does not retire " + histFile + ".",
					"inside a code fence":      "```\n" + sentence + "\n```",
				} {
					fx := newBuildFixture(t)
					writeFile(t, filepath.Join(fx.root, ".kogen/intents/old/intent.md"), "# Old\n\nSlug: old\nModel: not applicable — old\nAcceptance:\n- "+histFile+"\n", 0o644)
					writeFile(t, filepath.Join(fx.root, histFile), "// old steps\n", 0o644)
					fx.git("add", ".kogen/intents/old/intent.md", histFile)
					fx.git("commit", "-qm", "add old intent")
					cur, _ := os.ReadFile(filepath.Join(fx.root, project.IntentMDPath(specSlug)))
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), string(cur)+"\n"+text+"\n", 0o644)
					fx.approve(specSlug)
					head0 := fx.head()
					fx.prov.then(fx.prov.calls("shell", map[string]any{"command": "rm " + histFile}))
					_, outcome, _, _ := fx.runBuild(specSlug)
					if outcome.Error == nil || outcome.Error.Reason != "history_changed" || fx.head() != head0 {
						t.Fatalf("retirement %s permitted the deletion: %+v", name, outcome.Error)
					}
				}
				rd := w.checks["hist_ret_del"].([]any)
				if rd[0].(int) != 0 || rd[1].(*sys.Error) != nil || !rd[2].(bool) {
					t.Fatalf("deleting retired file failed: exit=%d err=%+v gone=%v", rd[0], rd[1], rd[2])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a Build deletes the earlier Intent's folder versus its step file under the sentence that retires all earlier Intent folders$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				oldSteps := "features/steps/old__steps.js"
				for name, doomed := range map[string]string{"folder": ".kogen/intents/old", "steps": oldSteps} {
					fx := newBuildFixture(t)
					writeFile(t, filepath.Join(fx.root, ".kogen/intents/old/intent.md"), "# Old\n", 0o644)
					writeFile(t, filepath.Join(fx.root, oldSteps), "// old steps\n", 0o644)
					fx.git("add", ".kogen/intents/old/intent.md", oldSteps)
					fx.git("commit", "-qm", "add old intent")
					cur, _ := os.ReadFile(filepath.Join(fx.root, project.IntentMDPath(specSlug)))
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), string(cur)+"\nThis change retires all earlier Intent folders.\n", 0o644)
					fx.approve(specSlug)
					fx.prov.then(fx.prov.calls("shell", map[string]any{"command": "rm -r " + doomed}))
					_, outcome, _, _ := fx.runBuild(specSlug)
					w.checks["all_folders_"+name] = []any{outcome.Error, fx.git("ls-tree", "-r", "--name-only", "HEAD", "--", doomed)}
				}
			},
		},
		{
			re: regexp.MustCompile(`^deleting the folder lands and deleting the step file stops as candidate/history_changed$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				folder, steps := w.checks["all_folders_folder"].([]any), w.checks["all_folders_steps"].([]any)
				if folder[0].(*sys.Error) != nil || folder[1].(string) != "" {
					t.Fatalf("deleting the folder did not land: err=%+v left=%q", folder[0], folder[1])
				}
				se := steps[0].(*sys.Error)
				if se == nil || se.Reason != "history_changed" || steps[1].(string) == "" {
					t.Fatalf("deleting the step file: got err=%+v left=%q, want history_changed and the file kept", se, steps[1])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a fresh kogen-build repository whose Intent allows adding a check to \.kogen/project\.yaml$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^Build runs with an edited \.kogen/project\.yaml versus a candidate that replaces it with a symlink$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				setupAllowed := func() (*buildFixture, string, string) {
					fx := newBuildFixture(t)
					marker := filepath.Join(fx.aux, "new-check-ran")
					cfg, err := project.LoadConfig(fx.root)
					if err != nil {
						t.Fatal(err)
					}
					writeFile(t, filepath.Join(fx.root, "added-check.sh"), "touch '"+marker+"'\n", 0o644)
					fx.git("add", "added-check.sh")
					fx.git("commit", "-qm", "added check script")
					cfg.Checks = append(cfg.Checks, project.Check{Name: "added-check", Run: "sh added-check.sh"})
					edited := project.RenderConfig(cfg)
					intentPath := filepath.Join(fx.root, project.IntentMDPath(specSlug))
					text, err := os.ReadFile(intentPath)
					if err != nil {
						t.Fatal(err)
					}
					allowed := project.ProtectedEdit{Path: project.ConfigPath, Reason: "add a check"}
					declaration := "This change edits protected file " + allowed.Path + ": " + allowed.Reason + ".\n\n## Tests"
					writeFile(t, intentPath, strings.Replace(string(text), "## Tests", declaration, 1), 0o644)
					fx.approve(specSlug, allowed)
					return fx, marker, edited
				}
				fxOK, marker, wantYAML := setupAllowed()
				fxOK.prov.then(fxOK.prov.calls(
					"write_file", map[string]any{"path": project.ConfigPath, "content": wantYAML},
					"write_file", map[string]any{"path": "app.txt", "content": "ok\n"},
				))
				e1, o1, _, _ := fxOK.runBuild(specSlug)
				_, markerErr := os.Stat(marker)
				show := exec.Command("git", "cat-file", "blob", "HEAD:.kogen/project.yaml")
				show.Dir, show.Env = fxOK.root, fxOK.gitEnv
				landedYAML, _ := show.Output()
				w.checks["allowed_ok"] = []any{e1, o1.Error, markerErr == nil, string(landedYAML) == wantYAML}

				fxBad, _, _ := setupAllowed()
				head0 := fxBad.head()
				fxBad.prov.then(fxBad.prov.calls("shell", map[string]any{"command": "cp .kogen/project.yaml copy.yaml; rm .kogen/project.yaml; ln -s ../copy.yaml .kogen/project.yaml"}))
				e2, o2, _, _ := fxBad.runBuild(specSlug)
				w.checks["allowed_bad"] = []any{e2, o2.Error, fxBad.head() == head0}
			},
		},
		{
			re: regexp.MustCompile(`^the edited Build runs the newly added check and lands the edited bytes, while the symlink stops as candidate/baseline_changed without committing$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				ok := w.checks["allowed_ok"].([]any)
				if ok[0].(int) != 0 || ok[1].(*sys.Error) != nil || !ok[2].(bool) || !ok[3].(bool) {
					t.Fatalf("allowed edit failed: exit=%d err=%+v ranNewCheck=%v editedBytes=%v", ok[0], ok[1], ok[2], ok[3])
				}
				bad := w.checks["allowed_bad"].([]any)
				se := bad[1].(*sys.Error)
				if bad[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "baseline_changed" || !bad[2].(bool) {
					t.Fatalf("symlink expected candidate/baseline_changed without commit: exit=%d err=%+v sameHead=%v", bad[0], se, bad[2])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a fresh kogen-build repository with configured checks$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^a candidate adds an unpermitted nolint comment versus one permitted by a standalone Intent sentence$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fxBad := newBuildFixture(t)
				writeFile(t, filepath.Join(fxBad.root, "code.go"), "package p\nfunc f() {}\n", 0o644)
				fxBad.git("add", "code.go")
				fxBad.git("commit", "-qm", "add code.go")
				fxBad.approve(specSlug)
				fxBad.prov.then(
					fxBad.prov.calls("write_file", map[string]any{"path": "code.go", "content": "package p\nfunc f() {} //nolint:errcheck\n"}),
					fxBad.prov.calls("write_file", map[string]any{"path": "code.go", "content": "package p\nfunc f() {}\n"}),
				)
				e1, _, _, _ := fxBad.runBuild(specSlug)
				sawSilencing := len(fxBad.prov.rawRequests()) >= 2 && strings.Contains(string(fxBad.prov.rawRequests()[1]), "added-silencing")
				if landed := fxBad.git("show", "HEAD:code.go"); strings.Contains(landed, "nolint") {
					t.Fatalf("unpermitted silencing comment was committed: %q", landed)
				}
				w.checks["sil_unpermitted"] = []any{e1, sawSilencing}

				fxOK := newBuildFixture(t)
				writeFile(t, filepath.Join(fxOK.root, "code.go"), "package p\nfunc f() {}\n", 0o644)
				fxOK.git("add", "code.go")
				fxOK.git("commit", "-qm", "add code.go")
				cur, _ := os.ReadFile(filepath.Join(fxOK.root, project.IntentMDPath(specSlug)))
				writeFile(t, filepath.Join(fxOK.root, project.IntentMDPath(specSlug)), string(cur)+"\nThis change silences errcheck in code.go: intentional test fixture.\n", 0o644)
				fxOK.approve(specSlug)
				fxOK.prov.then(fxOK.prov.calls("write_file", map[string]any{"path": "code.go", "content": "package p\nfunc f() {} //nolint:errcheck\n"}))
				e2, o2, _, err2 := fxOK.runBuild(specSlug)
				w.checks["sil_permitted"] = []any{e2, o2.Error, len(fxOK.prov.rawRequests()), err2}
			},
		},
		{
			re: regexp.MustCompile(`^the unpermitted comment fails the added-silencing check while the permitted comment passes$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				u := w.checks["sil_unpermitted"].([]any)
				if u[0].(int) != 0 || !u[1].(bool) {
					t.Fatalf("unpermitted nolint did not trigger added-silencing: %+v", u)
				}
				sentence := "This change silences errcheck in code.go: intentional test fixture."
				for name, text := range map[string]string{
					"another rule":             "This change silences gosec in code.go: intentional test fixture.",
					"another path":             "This change silences errcheck in other.go: intentional test fixture.",
					"inside a longer sentence": "Never claim: " + sentence,
				} {
					fx := newBuildFixture(t)
					writeFile(t, filepath.Join(fx.root, "code.go"), "package p\nfunc f() {}\n", 0o644)
					fx.git("add", "code.go")
					fx.git("commit", "-qm", "add code.go")
					cur, _ := os.ReadFile(filepath.Join(fx.root, project.IntentMDPath(specSlug)))
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), string(cur)+"\n"+text+"\n", 0o644)
					fx.approve(specSlug)
					fx.prov.then(
						fx.prov.calls("write_file", map[string]any{"path": "code.go", "content": "package p\nfunc f() {} //nolint:errcheck\n"}),
						fx.prov.calls("write_file", map[string]any{"path": "code.go", "content": "package p\nfunc f() {}\n"}),
					)
					fx.runBuild(specSlug)
					if reqs := fx.prov.rawRequests(); len(reqs) < 2 || !strings.Contains(string(reqs[1]), "added-silencing") {
						t.Fatalf("a sentence naming %s permitted the comment", name)
					}
				}
				p := w.checks["sil_permitted"].([]any)
				if p[0].(int) != 0 || p[1].(*sys.Error) != nil || p[2].(int) != 1 {
					t.Fatalf("permitted nolint failed: %+v", p)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a repository has an out-of-scope check already failing on the untouched tree$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx := newBuildFixture(t, func(cfg *project.Config) {
					cfg.Checks = []project.Check{
						{Name: "in-scope", Run: "true"},
						{Name: "unrelated-lint", Run: "echo broken-elsewhere; exit 1"},
					}
				})
				fx.prov.then(fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "fixed\n"}))
				exit, outcome, _, _ := fx.runBuild(specSlug)
				w.checks["prefail"] = []any{exit, outcome, len(fx.prov.rawRequests())}
			},
		},
		{
			re: regexp.MustCompile(`^Build records failed_before_any_edit and stops as environment/repo_pre_failing once in-scope checks pass$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["prefail"].([]any)
				out := r[1].(*build.Outcome)
				if r[0].(int) == 0 || out.Error == nil || out.Error.Class != "environment" || out.Error.Reason != "repo_pre_failing" || r[2].(int) != 1 {
					t.Fatalf("expected environment/repo_pre_failing after 1 builder round, got exit=%d reqs=%d out=%+v", r[0], r[2], out)
				}
				if len(out.PreFailingChecks) != 1 || out.PreFailingChecks[0].Name != "unrelated-lint" || !out.PreFailingChecks[0].FailedBeforeAnyEdit {
					t.Fatalf("unexpected PreFailingChecks: %+v", out.PreFailingChecks)
				}
				fx := newBuildFixture(t, func(cfg *project.Config) {
					cfg.Checks = []project.Check{{Name: "scoped-lint", Run: "test -f repaired"}}
				})
				cur, _ := os.ReadFile(filepath.Join(fx.root, project.IntentMDPath(specSlug)))
				writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), strings.Replace(string(cur), "## Tests", "## Request\nMake scoped-lint pass.\n\n## Tests", 1), 0o644)
				fx.approve(specSlug)
				fx.prov.then(
					fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "fixed\n"}),
					fx.prov.calls("write_file", map[string]any{"path": "repaired", "content": "yes\n"}),
				)
				exit, outcome, _, _ := fx.runBuild(specSlug)
				if exit != 0 || outcome.Error != nil || len(fx.prov.rawRequests()) != 2 {
					t.Fatalf("an in-scope pre-failing check was not returned to the builder: exit=%d err=%+v", exit, outcome.Error)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a repository opts into \.kogen/check-applicability\.json in protect$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				makeAppFX := func(optIn bool) (*buildFixture, string, string, string) {
					fx := newBuildFixture(t, func(cfg *project.Config) {
						if optIn {
							cfg.Protect = []string{".kogen/check-applicability.json"}
						}
					})
					logA := filepath.Join(fx.aux, "log-a")
					logB := filepath.Join(fx.aux, "log-b")
					logReq := filepath.Join(fx.aux, "log-req")
					cfg, _ := project.LoadConfig(fx.root)
					cfg.Checks = []project.Check{
						{Name: "chk-a", Run: "echo ran >> '" + logA + "'"},
						{Name: "chk-b", Run: "echo ran >> '" + logB + "'"},
						{Name: "chk-req", Run: "echo ran >> '" + logReq + "'"},
					}
					writeFile(t, filepath.Join(fx.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
					policy := `{"chk-a":{"prefixes":["a",".kogen/intents/fixture","features/steps"]},"chk-b":{"prefixes":["b"]},"chk-req":{"always_required":true}}`
					writeFile(t, filepath.Join(fx.root, ".kogen/check-applicability.json"), policy+"\n", 0o644)
					writeFile(t, filepath.Join(fx.root, "a/one.txt"), "1\n", 0o644)
					writeFile(t, filepath.Join(fx.root, "b/two.txt"), "2\n", 0o644)
					writeFile(t, filepath.Join(fx.root, "unmapped.txt"), "u\n", 0o644)
					fx.git("add", ".kogen/project.yaml", ".kogen/check-applicability.json", "a/one.txt", "b/two.txt", "unmapped.txt")
					fx.git("commit", "-qm", "applicability")
					fx.approve(specSlug)
					return fx, logA, logB, logReq
				}
				lines := func(p string) int {
					b, err := os.ReadFile(p)
					if err != nil {
						return 0
					}
					return len(strings.Split(strings.TrimSpace(string(b)), "\n"))
				}
				fxMapped, logA1, logB1, logReq1 := makeAppFX(true)
				fxMapped.prov.then(fxMapped.prov.calls("write_file", map[string]any{"path": "a/one.txt", "content": "changed\n"}))
				e1, _, _, _ := fxMapped.runBuild(specSlug)
				w.checks["app_mapped"] = []any{e1, lines(logA1), lines(logB1), lines(logReq1)}

				fxUnmapped, logA2, logB2, logReq2 := makeAppFX(true)
				fxUnmapped.prov.then(fxUnmapped.prov.calls("write_file", map[string]any{"path": "unmapped.txt", "content": "changed\n"}))
				e2, _, _, _ := fxUnmapped.runBuild(specSlug)
				w.checks["app_unmapped"] = []any{e2, lines(logA2), lines(logB2), lines(logReq2)}

				fxMixed, logA4, logB4, logReq4 := makeAppFX(true)
				fxMixed.prov.then(fxMixed.prov.calls(
					"write_file", map[string]any{"path": "a/one.txt", "content": "changed\n"},
					"write_file", map[string]any{"path": "unmapped.txt", "content": "changed\n"},
				))
				e4, _, _, _ := fxMixed.runBuild(specSlug)
				if e4 != 0 || lines(logA4) < 2 || lines(logB4) < 2 || lines(logReq4) < 2 {
					t.Fatalf("mapped plus unmapped edit did not run every check: exit=%d a=%d b=%d req=%d", e4, lines(logA4), lines(logB4), lines(logReq4))
				}

				fxNoOpt, logA3, logB3, logReq3 := makeAppFX(false)
				fxNoOpt.prov.then(fxNoOpt.prov.calls("write_file", map[string]any{"path": "a/one.txt", "content": "changed\n"}))
				e3, _, _, _ := fxNoOpt.runBuild(specSlug)
				w.checks["app_no_optin"] = []any{e3, lines(logA3), lines(logB3), lines(logReq3)}
			},
		},
		{
			re: regexp.MustCompile(`^mapped edits skip non-matching checks while an unmapped edit runs all configured checks$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				m1 := w.checks["app_mapped"].([]any)
				m2 := w.checks["app_unmapped"].([]any)
				m3 := w.checks["app_no_optin"].([]any)
				if m1[0].(int) != 0 || m1[1].(int) < 2 || m1[2].(int) != 1 || m1[3].(int) < 2 {
					t.Fatalf("mapped edit expected chk-a/chk-req baseline+pass (>=2) and chk-b baseline-only (1), got %+v", m1)
				}
				if m2[0].(int) != 0 || m2[1].(int) < 2 || m2[2].(int) < 2 || m2[3].(int) < 2 {
					t.Fatalf("unmapped edit expected all checks baseline+pass (>=2), got %+v", m2)
				}
				if m3[0].(int) != 0 || m3[1].(int) < 2 || m3[2].(int) < 2 || m3[3].(int) < 2 {
					t.Fatalf("unprotected applicability policy should not skip chk-b: %+v", m3)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the builder leaves a failing tree unchanged across repeated text-only rounds$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				counter := filepath.Join(w.fx.aux, "verify-count")
				cfg, _ := project.LoadConfig(w.fx.root)
				cfg.Checks = []project.Check{{Name: "fail-on-red", Run: "echo x >> '" + counter + "'; ! grep -qx red app.txt"}}
				writeFile(t, filepath.Join(w.fx.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
				w.fx.git("add", ".kogen/project.yaml")
				w.fx.git("commit", "-qm", "add counter check")
				w.fx.approve(specSlug)
				w.fx.prov.then(w.fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}))
				for range 12 {
					w.fx.prov.then(w.fx.prov.says("Pass remains red; no edits made."))
				}
				exit, outcome, _, _ := w.fx.runBuild(specSlug)
				b, _ := os.ReadFile(counter)
				runs := len(strings.Split(strings.TrimSpace(string(b)), "\n"))
				id := w.fx.runIDs()[0]
				logBytes, _ := os.ReadFile(filepath.Join(w.fx.root, ".kogen/local/runs", id, "log.jsonl"))
				app, _ := os.ReadFile(filepath.Join(w.fx.root, "app.txt"))
				if string(app) != "red\n" {
					t.Fatalf("no_progress did not keep the candidate edit: %q", app)
				}
				w.checks["noprog"] = []any{exit, outcome.Error, runs, string(logBytes)}

				rounds := []string{"red"}
				for range 12 {
					rounds = append(rounds, "skip")
				}
				exit, outcome, fx, ext := runDesignBuild(t, designScript{plain: true, rounds: rounds})
				app, _ = os.ReadFile(filepath.Join(fx.root, "app.txt"))
				w.checks["noprog_ext"] = []any{exit, outcome.Error, ext.starts, string(app)}
			},
		},
		{
			re: regexp.MustCompile(`^Build stops as candidate/no_progress after one fresh recovery conversation without re-running verification on unchanged rounds$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["noprog"].([]any)
				se := r[1].(*sys.Error)
				logStr := r[3].(string)
				passCount := strings.Count(logStr, `"event":"pass"`)
				if r[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "no_progress" || r[2].(int) != 1 || passCount != 1 || !strings.Contains(logStr, `"conversations":2`) {
					t.Fatalf("expected no_progress with 1 check run, 1 pass event, and 2 conversations, got exit=%d err=%+v runs=%d passes=%d", r[0], se, r[2], passCount)
				}
				x := w.checks["noprog_ext"].([]any)
				if xe := x[1].(*sys.Error); x[0].(int) == 0 || xe == nil || xe.Reason != "no_progress" || x[2].(int) != 2 || x[3].(string) != "red\n" {
					t.Fatalf("external builder expected one fresh recovery conversation then no_progress with edits kept: %+v", x)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the builder reports an unbacked blocker versus a blocker backed by a red pass$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx := newBuildFixture(t)
				fx.prov.then(
					fx.prov.calls(
						"report_blocker", map[string]any{"paths": []string{project.FeaturePath(specSlug)}, "reason": "premature", "evidence": "none yet"},
						"write_file", map[string]any{"path": "app.txt", "content": "red\n"},
					),
					fx.prov.calls("report_blocker", map[string]any{"paths": []string{specSteps}, "reason": "contradiction", "evidence": "acceptance failed"}),
					fx.prov.calls("report_blocker", map[string]any{"paths": []string{project.FeaturePath(specSlug)}, "reason": "contradiction", "evidence": "acceptance failed"}),
				)
				exit, outcome, out, _ := fx.runBuild(specSlug)
				reqs := fx.prov.rawRequests()
				sawUnbacked := len(reqs) == 3 && strings.Contains(string(reqs[1]), `"call_id":"call-1"`)
				w.checks["blocker"] = []any{exit, outcome.Error, sawUnbacked, strings.Contains(out, "BUILDER-REPORTED")}
			},
		},
		{
			re: regexp.MustCompile(`^the unbacked blocker returns feedback without stopping while the backed blocker stops as candidate/build_blocked$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["blocker"].([]any)
				se := r[1].(*sys.Error)
				if r[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "build_blocked" || !r[2].(bool) || !r[3].(bool) {
					t.Fatalf("blocker check failed: exit=%d err=%+v sawUnbacked=%v builderReported=%v", r[0], se, r[2], r[3])
				}
			},
		},
		{
			re: regexp.MustCompile(`^independent review repeatedly ends as review_invalid on a green tree$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx := newBuildFixture(t)
				fx.prov.then(fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "ok\n"}))
				for range 12 {
					fx.prov.then(fx.prov.says("All good without submit_review."))
				}
				exit, outcome, _, _ := fx.runBuild(specSlug, func(in *build.Input) {
					in.Reviewer = nil
				})
				ids := fx.runIDs()
				cpBytes, _ := os.ReadFile(filepath.Join(fx.root, ".kogen/local/runs", ids[0], "checkpoint.json"))
				logBytes, _ := os.ReadFile(filepath.Join(fx.root, ".kogen/local/runs", ids[0], "log.jsonl"))
				w.checks["revinv"] = []any{exit, outcome.Error, strings.Count(string(logBytes), `"event":"review"`), string(cpBytes)}
			},
		},
		{
			re: regexp.MustCompile(`^Build automatically runs 3 fresh reviews before stopping with a review_only checkpoint$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["revinv"].([]any)
				se := r[1].(*sys.Error)
				if r[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "review_invalid" || r[2].(int) != 4 || !strings.Contains(r[3].(string), `"stage":"review_only"`) {
					t.Fatalf("expected 4 total review events (1 + 3 retries) and review_only stage, got exit=%d err=%+v reviews=%d", r[0], se, r[2])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a fresh kogen-build repository with a kogen-design-reference Intent and executable scripts/screen whose acceptance already passes on start HEAD$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx := newBuildFixture(t)
				writeFile(t, filepath.Join(fx.root, "scripts/screen"), "#!/bin/sh\nexit 0\n", 0o755)
				writeFile(t, filepath.Join(fx.root, "features/existing.feature"), "Feature: Existing\n", 0o644)
				fx.git("add", "scripts/screen", "features/existing.feature")
				fx.git("commit", "-qm", "screen setup")
				intent := "# Screen\n\nSlug: " + specSlug + "\nModel: not applicable — screen\n\nAcceptance:\n- " + project.FeaturePath(specSlug) + "\n\n```kogen-design-reference\n[{\"file\":\"home.png\",\"sha256\":\"abc\",\"governs\":\"layout\",\"capture\":\"home.png\"}]\n```\n"
				writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), intent, 0o644)
				_ = os.Remove(filepath.Join(fx.root, specSteps))
				fx.approve(specSlug)
				w.fx = fx
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^the native screen Build runs its first green pass$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.fx.prov.then(w.fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "screen-ok\n"}))
				exit, outcome, _, _ := w.fx.runBuild(specSlug)
				ids := w.fx.runIDs()
				cpBytes, _ := os.ReadFile(filepath.Join(w.fx.root, ".kogen/local/runs", ids[0], "checkpoint.json"))
				w.checks["screen"] = []any{exit, outcome.Error, string(w.fx.prov.rawRequests()[0]), string(cpBytes)}

				fxSteps := newBuildFixture(t)
				writeFile(t, filepath.Join(fxSteps.root, "scripts/screen"), "#!/bin/sh\nexit 0\n", 0o755)
				writeFile(t, filepath.Join(fxSteps.root, "features/existing.feature"), "Feature: Existing\n", 0o644)
				fxSteps.git("add", "scripts/screen", "features/existing.feature")
				fxSteps.git("commit", "-qm", "screen setup with steps")
				intentSteps := "# Screen\n\nSlug: " + specSlug + "\nModel: not applicable — screen\n\nAcceptance:\n- " + project.FeaturePath(specSlug) + "\n- " + specSteps + "\n\n```kogen-design-reference\n[{\"file\":\"home.png\",\"sha256\":\"abc\",\"governs\":\"layout\",\"capture\":\"home.png\"}]\n```\n"
				writeFile(t, filepath.Join(fxSteps.root, project.IntentMDPath(specSlug)), intentSteps, 0o644)
				fxSteps.approve(specSlug)
				fxSteps.prov.then(fxSteps.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "screen-ok\n"}))
				_, _, _, _ = fxSteps.runBuild(specSlug)
				sIDs := fxSteps.runIDs()
				cpSteps, _ := os.ReadFile(filepath.Join(fxSteps.root, ".kogen/local/runs", sIDs[0], "checkpoint.json"))
				w.checks["screen_steps_cp"] = string(cpSteps)
			},
		},
		{
			re: regexp.MustCompile(`^the opening brief replaces the acceptance line with scripts/screen, protects features/ and scripts/screen, and stops as candidate/acceptance_passes_on_base$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["screen"].([]any)
				se := r[1].(*sys.Error)
				brief := r[2].(string)
				cp := r[3].(string)
				if r[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "acceptance_passes_on_base" {
					t.Fatalf("expected acceptance_passes_on_base, got exit=%d err=%+v", r[0], se)
				}
				protected := screenProtected(t, cp)
				if !strings.Contains(brief, "scripts/screen home ") || strings.Contains(brief, sharedAccept) || !slices.Contains(protected, "scripts/screen") || !slices.Contains(protected, "features/existing.feature") {
					t.Fatalf("screen brief or protection missing: %v", protected)
				}
				for name, variant := range map[string]struct {
					mode  os.FileMode
					model string
				}{
					"a non-executable scripts/screen": {0o644, "Model: not applicable — screen\n"},
					"a request Intent":                {0o755, "Model: not applicable — the request is the whole contract\n\n## Request\nBuild it.\n"},
				} {
					fx := newBuildFixture(t)
					writeFile(t, filepath.Join(fx.root, "scripts/screen"), "#!/bin/sh\nexit 0\n", variant.mode)
					fx.git("add", "scripts/screen")
					fx.git("commit", "-qm", "screen setup")
					intent := "# Screen\n\nSlug: " + specSlug + "\n" + variant.model + "\nAcceptance:\n- " + project.FeaturePath(specSlug) + "\n- " + specSteps + "\n\n```kogen-design-reference\n[{\"file\":\"home.png\",\"sha256\":\"abc\",\"governs\":\"layout\",\"capture\":\"home.png\"}]\n```\n"
					writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), intent, 0o644)
					fx.approve(specSlug)
					fx.prov.then(fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "plain\n"}))
					exit, outcome, _, _ := fx.runBuild(specSlug)
					if first := string(fx.prov.rawRequests()[0]); exit != 0 || outcome.Error != nil || strings.Contains(first, "scripts/screen home ") {
						t.Fatalf("%s made a screen Build: exit=%d err=%+v", name, exit, outcome.Error)
					}
				}
				if strings.Contains(w.checks["screen_steps_cp"].(string), "features/existing.feature") {
					t.Fatalf("screen Build with steps file in Acceptance should not protect features/")
				}
			},
		},
		{
			re: regexp.MustCompile(`^an external image-capable builder finishes green with a kept capture and makes two unchanged rounds without opening both files$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				exit, outcome, fx, ext := runDesignBuild(t, designScript{rounds: []string{"edit", "skip", "skip"}})
				w.checks["design_cmp"] = []any{exit, outcome.Error, fx.reviewer.calls, ext.idx}
				exit, outcome, fx, ext = runDesignBuild(t, designScript{rounds: []string{"edit", "picture", "capture"}})
				w.checks["design_half"] = []any{exit, outcome.Error, fx.reviewer.calls, ext.idx}
				exit, outcome, fx, ext = runDesignBuild(t, designScript{rounds: []string{"edit", "skip", "both"}})
				w.checks["design_both"] = []any{exit, outcome.Error, fx.reviewer.calls, ext.idx}
				asked := ext.inputs[1]
				for _, want := range []string{"cited/home.png", "home.png"} {
					if !strings.Contains(asked, want) {
						t.Fatalf("comparison request does not name %s: %s", want, asked)
					}
				}
				exit, outcome, fx, ext = runDesignBuild(t, designScript{screen: true, rounds: []string{"edit", "edit2", "both"}})
				logBytes, _ := os.ReadFile(filepath.Join(fx.root, ".kogen/local/runs", fx.runIDs()[0], "log.jsonl"))
				w.checks["design_screen"] = []any{exit, outcome.Error, strings.Count(string(logBytes), `"event":"start_acceptance"`), ext.idx}
			},
		},
		{
			re: regexp.MustCompile(`^Build stops as candidate/design_comparison_missing$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				for _, k := range []string{"design_cmp", "design_half"} {
					r := w.checks[k].([]any)
					se := r[1].(*sys.Error)
					if r[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != "design_comparison_missing" || r[2].(int) != 0 || r[3].(int) != 3 {
						t.Fatalf("%s: expected candidate/design_comparison_missing before review after 3 rounds, got exit=%d err=%+v reviews=%d rounds=%d", k, r[0], se, r[2], r[3])
					}
				}
				r := w.checks["design_both"].([]any)
				if r[0].(int) != 0 || r[1].(*sys.Error) != nil || r[2].(int) != 1 {
					t.Fatalf("opening both files did not reach review: %+v", r)
				}
				sc := w.checks["design_screen"].([]any)
				if sc[0].(int) != 0 || sc[1].(*sys.Error) != nil || sc[2].(int) != 1 || sc[3].(int) != 3 {
					t.Fatalf("screen Build with a red start acceptance must run it once and land: %+v", sc)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a stopped native Build checkpoint in a kogen-build repository$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.fx, w.runID = makeStoppedBuilder(t)
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^build\.Resume runs with an invalid ID, an unknown ID, a corrupt checkpoint, a drifted candidate file, a modified approval file, and a staged index change$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				runCase := func(name string, fn func() (*buildFixture, string)) {
					fx, id := fn()
					before := len(fx.runIDs())
					exit, outcome, _, _ := fx.runResume(id)
					w.checks[name] = []any{exit, outcome.Error, len(fx.runIDs()) == before}
				}
				runCase("bad_id", func() (*buildFixture, string) {
					fx, id := makeStoppedBuilder(t)
					cp, _ := os.ReadFile(filepath.Join(fx.root, ".kogen/local/runs", id, "checkpoint.json"))
					writeFile(t, filepath.Join(fx.root, ".kogen/local/runs", "NOT-HEX!", "checkpoint.json"), string(cp), 0o600)
					return fx, "NOT-HEX!"
				})
				for _, shape := range []string{"ABCDEF12", "abc123", "abcdef123", "abcdefg1"} {
					runCase("shape_"+shape, func() (*buildFixture, string) {
						fx, id := makeStoppedBuilder(t)
						cp, _ := os.ReadFile(filepath.Join(fx.root, ".kogen/local/runs", id, "checkpoint.json"))
						writeFile(t, filepath.Join(fx.root, ".kogen/local/runs", shape, "checkpoint.json"), string(cp), 0o600)
						return fx, shape
					})
				}
				runCase("missing_id", func() (*buildFixture, string) { return w.fx, "deadbeef" })
				runCase("corrupt_cp", func() (*buildFixture, string) {
					fx, id := makeStoppedBuilder(t)
					cp, _ := os.ReadFile(filepath.Join(fx.root, ".kogen/local/runs", id, "checkpoint.json"))
					var doc map[string]any
					if err := json.Unmarshal(cp, &doc); err != nil {
						t.Fatal(err)
					}
					doc["version"] = 99
					unsupported, _ := json.Marshal(doc)
					writeFile(t, filepath.Join(fx.root, ".kogen/local/runs", id, "checkpoint.json"), string(unsupported), 0o600)
					return fx, id
				})
				runCase("malformed_cp", func() (*buildFixture, string) {
					fx, id := makeStoppedBuilder(t)
					writeFile(t, filepath.Join(fx.root, ".kogen/local/runs", id, "checkpoint.json"), `{bad`, 0o600)
					return fx, id
				})
				runCase("drift", func() (*buildFixture, string) {
					fx, id := makeStoppedBuilder(t)
					writeFile(t, filepath.Join(fx.root, "app.txt"), "drifted\n", 0o644)
					return fx, id
				})
				runCase("approval", func() (*buildFixture, string) {
					fx, id := makeStoppedBuilder(t)
					ap := project.ApprovalPath(fx.root, specSlug)
					b, _ := os.ReadFile(ap)
					writeFile(t, ap, string(b)+" ", 0o644)
					return fx, id
				})
				runCase("index", func() (*buildFixture, string) {
					fx, id := makeStoppedBuilder(t)
					fx.git("add", "app.txt")
					return fx, id
				})
			},
		},
		{
			re: regexp.MustCompile(`^every invalid resume refuses with its expected reason before creating any new run directory$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				want := map[string]string{
					"bad_id":          "resume_unsupported",
					"shape_ABCDEF12":  "resume_unsupported",
					"shape_abc123":    "resume_unsupported",
					"shape_abcdef123": "resume_unsupported",
					"shape_abcdefg1":  "resume_unsupported",
					"missing_id":      "resume_unsupported",
					"corrupt_cp":      "resume_refused",
					"malformed_cp":    "resume_refused",
					"drift":           "resume_refused",
					"approval":        "resume_refused",
					"index":           "resume_refused",
				}
				for k, reason := range want {
					r := w.checks[k].([]any)
					se := r[1].(*sys.Error)
					if r[0].(int) == 0 || se == nil || se.Class != "candidate" || se.Reason != reason || !r[2].(bool) {
						t.Fatalf("%s: exit=%d err=%+v noNewRun=%v want=candidate/%s", k, r[0], se, r[2], reason)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^a kogen-build repository with a definite StageCommitFailed checkpoint and another repository with a StageLanded Build$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.fx, w.runID = makeCommitFailed(t)
				w.fx2 = newBuildFixture(t)
				w.fx2.prov.then(w.fx2.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "landed\n"}))
				if exit, _, _, err := w.fx2.runBuild(specSlug); exit != 0 || err != nil {
					t.Fatalf("seed landed build failed: %d %v", exit, err)
				}
				w.checks = map[string]any{"landed_id": w.fx2.runIDs()[0]}
			},
		},
		{
			re: regexp.MustCompile(`^build\.Resume runs on each checkout$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				provBefore := len(w.fx.prov.rawRequests())
				revBefore := w.fx.reviewer.calls
				head0 := w.fx.head()
				e1, o1, _, err1 := w.fx.runResume(w.runID)
				w.checks["cf"] = []any{e1, o1.Error, err1, w.fx.head() != head0, len(w.fx.prov.rawRequests()) == provBefore, w.fx.reviewer.calls == revBefore}

				head2 := w.fx2.head()
				runs2 := len(w.fx2.runIDs())
				e2, o2, out2, err2 := w.fx2.runResume(w.checks["landed_id"].(string))
				w.checks["landed"] = []any{e2, o2.Error, err2, w.fx2.head() == head2, len(w.fx2.runIDs()) == runs2, out2, head2}
			},
		},
		{
			re: regexp.MustCompile(`^the commit_failed resume commits the reviewed tree directly without builder, check, or review runs$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["cf"].([]any)
				if r[0].(int) != 0 || r[1].(*sys.Error) != nil || r[2] != nil || !r[3].(bool) || !r[4].(bool) || !r[5].(bool) {
					t.Fatalf("commit_failed resume failed: %+v", r)
				}
				ids := w.fx.runIDs()
				if len(ids) != 2 {
					t.Fatalf("commit_failed resume did not start a child run: %v", ids)
				}
				for _, id := range ids {
					if id != w.runID {
						logBytes, _ := os.ReadFile(filepath.Join(w.fx.root, ".kogen/local/runs", id, "log.jsonl"))
						logStr := string(logBytes)
						if !strings.Contains(logStr, w.runID) {
							t.Fatalf("child run log did not link parent %s: %s", w.runID, logStr)
						}
						if strings.Contains(logStr, `"event":"pass"`) {
							t.Fatalf("commit_failed resume unexpectedly ran verification pass")
						}
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^the landed resume exits 0 without creating a new commit or run$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["landed"].([]any)
				if r[0].(int) != 0 || r[2] != nil || !r[3].(bool) || !r[4].(bool) || !strings.Contains(r[5].(string), r[6].(string)) {
					t.Fatalf("landed resume failed: %+v", r)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a kogen-build repository with a StageCommitFailed checkpoint whose branch HEAD advances cleanly on an unrelated file$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.fx, w.runID = makeCommitFailed(t)
				start := w.fx.head()
				moved := advanceBranchWithoutCheckout(t, w.fx, start, "other.txt", "upstream\n")
				w.checks = map[string]any{"movedHead": moved, "revBefore": w.fx.reviewer.calls}
			},
		},
		{
			re: regexp.MustCompile(`^build\.Resume runs on the moved branch$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				exit, outcome, _, err := w.fx.runResume(w.runID)
				w.checks["moved_res"] = []any{exit, outcome.Error, err, w.fx.head(), w.fx.git("rev-parse", "HEAD^"), w.fx.reviewer.calls}
			},
		},
		{
			re: regexp.MustCompile(`^Resume replays the delta onto the moved HEAD, runs fresh verification and fresh review, and commits on top of the moved HEAD$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["moved_res"].([]any)
				if r[0].(int) != 0 || r[1].(*sys.Error) != nil || r[2] != nil {
					t.Fatalf("moved-base resume failed: %+v", r)
				}
				if r[4].(string) != w.checks["movedHead"].(string) || r[5].(int) <= w.checks["revBefore"].(int) {
					t.Fatalf("expected commit on top of movedHead with fresh review: %+v", r)
				}
				if w.fx.git("show", "HEAD:app.txt") != "candidate" || w.fx.git("show", "HEAD:other.txt") != "upstream" {
					t.Fatalf("rebased commit missing merged files")
				}
				verified := false
				for _, id := range w.fx.runIDs() {
					if id != w.runID {
						log, _ := os.ReadFile(filepath.Join(w.fx.root, ".kogen/local/runs", id, "log.jsonl"))
						verified = verified || strings.Contains(string(log), `"event":"pass"`)
					}
				}
				if !verified {
					t.Fatal("moved-base resume ran no fresh verification")
				}
			},
		},
		{
			re: regexp.MustCompile(`^instead the moved HEAD is detached, modifies a protected file, or conflicts with the candidate$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fxDet, idDet := makeCommitFailed(t)
				hDet := advanceBranchWithoutCheckout(t, fxDet, fxDet.head(), "other.txt", "upstream\n")
				fxDet.git("update-ref", "--no-deref", "HEAD", hDet)
				runsDetBefore := len(fxDet.runIDs())
				e0, o0, _, _ := fxDet.runResume(idDet)
				w.checks["bad_detached"] = []any{e0, o0.Error, fxDet.head() == hDet, len(fxDet.runIDs()) == runsDetBefore}

				fxProt, idProt := makeCommitFailed(t)
				cfg, _ := project.LoadConfig(fxProt.root)
				cfg.Protect = []string{"protected.txt"}
				hProt := advanceBranchWithoutCheckout(t, fxProt, fxProt.head(), ".kogen/project.yaml", project.RenderConfig(cfg))
				runsProtBefore := len(fxProt.runIDs())
				e1, o1, _, _ := fxProt.runResume(idProt)
				w.checks["bad_prot"] = []any{e1, o1.Error, fxProt.head() == hProt, len(fxProt.runIDs()) == runsProtBefore}

				fxBase, idBase := makeCommitFailed(t)
				hBase := advanceBranchWithoutCheckout(t, fxBase, fxBase.head(), specSteps, "// upstream steps\n")
				runsBaseBefore := len(fxBase.runIDs())
				e3, o3, _, _ := fxBase.runResume(idBase)
				w.checks["bad_baseline"] = []any{e3, o3.Error, fxBase.head() == hBase, len(fxBase.runIDs()) == runsBaseBefore}

				fxConf, idConf := makeCommitFailed(t)
				hConf := advanceBranchWithoutCheckout(t, fxConf, fxConf.head(), "app.txt", "upstream-conflict\n")
				runsConfBefore := len(fxConf.runIDs())
				e2, o2, _, _ := fxConf.runResume(idConf)
				w.checks["bad_conf"] = []any{e2, o2.Error, fxConf.head() == hConf, len(fxConf.runIDs()) == runsConfBefore}
			},
		},
		{
			re: regexp.MustCompile(`^Resume refuses without moving HEAD$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				for _, k := range []string{"bad_detached", "bad_prot", "bad_baseline", "bad_conf"} {
					r := w.checks[k].([]any)
					se := r[1].(*sys.Error)
					if r[0].(int) == 0 || se == nil || se.Reason != "resume_refused" || !r[2].(bool) || !r[3].(bool) {
						t.Fatalf("%s expected resume_refused without moving HEAD or creating a run: %+v", k, r)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^PrepareContinuation runs on an eligible checkpoint and on a drifted checkpoint$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				binding := build.ContinuationBinding{Host: "h1", Claim: "c1", Attempt: "a1", RequestRevision: "3", RequestHash: "rh1"}
				s, _, _ := w.fx.session()
				in := build.ResumeInput{Deps: w.fx.deps(nil), Project: w.fx.root, ID: w.runID}
				objsBefore := countGitObjects(t, w.fx.root)
				runsBefore := len(w.fx.runIDs())
				provBefore := len(w.fx.prov.rawRequests())
				planOK, errOK := in.PrepareContinuation(context.Background(), s, binding)
				objsAfter := countGitObjects(t, w.fx.root)
				runsAfter := len(w.fx.runIDs())
				provAfter := len(w.fx.prov.rawRequests())

				fxDrift, idDrift := makeStoppedBuilder(t)
				writeFile(t, filepath.Join(fxDrift.root, "app.txt"), "drifted\n", 0o644)
				sd, _, _ := fxDrift.session()
				inD := build.ResumeInput{Deps: fxDrift.deps(nil), Project: fxDrift.root, ID: idDrift}
				dObjs0, dRuns0, dProv0 := countGitObjects(t, fxDrift.root), len(fxDrift.runIDs()), len(fxDrift.prov.rawRequests())
				planDrift, errDrift := inD.PrepareContinuation(context.Background(), sd, binding)
				dNoWrites := dObjs0 == countGitObjects(t, fxDrift.root) && dRuns0 == len(fxDrift.runIDs()) && dProv0 == len(fxDrift.prov.rawRequests())

				w.checks["binding"] = binding
				w.checks["plan_ok"] = planOK
				w.checks["err_ok"] = errOK
				w.checks["no_writes"] = objsBefore == objsAfter && runsBefore == runsAfter && provBefore == provAfter && dNoWrites
				w.checks["plan_drift"] = planDrift
				w.checks["err_drift"] = errDrift
			},
		},
		{
			re: regexp.MustCompile(`^PrepareContinuation writes no Git objects or runs, echoes binding, lists required roles and checks, and reports held_reason on drift$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				planOK := w.checks["plan_ok"].(build.ContinuationPlan)
				planDrift := w.checks["plan_drift"].(build.ContinuationPlan)
				if w.checks["err_ok"] != nil || !w.checks["no_writes"].(bool) || planOK.Binding != w.checks["binding"].(build.ContinuationBinding) || !slices.Equal(planOK.RequiredRoles, []string{"build", "review"}) || len(planOK.RequiredChecks) != 1 || planOK.RequiredChecks[0] != "true" {
					t.Fatalf("PrepareContinuation ok failed: err=%v noWrites=%v plan=%+v", w.checks["err_ok"], w.checks["no_writes"], planOK)
				}
				if w.checks["err_drift"] == nil || planDrift.HeldReason == "" {
					t.Fatalf("PrepareContinuation drift expected held_reason: err=%v plan=%+v", w.checks["err_drift"], planDrift)
				}
			},
		},
		{
			re: regexp.MustCompile(`^ExecuteContinuation runs with nil admission, mismatched binding, failing admission, and valid admission$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				binding := w.checks["binding"].(build.ContinuationBinding)
				planOK := w.checks["plan_ok"].(build.ContinuationPlan)
				s, _, _ := w.fx.session()
				in := build.ResumeInput{Deps: w.fx.deps(&build.Outcome{}), Project: w.fx.root, ID: w.runID}
				runs0 := len(w.fx.runIDs())
				eNil, errNil := in.ExecuteContinuation(context.Background(), s, planOK, binding, nil)
				stalePlan := planOK
				stalePlan.CandidateTree = strings.Repeat("0", 40)
				eStale, errStale := in.ExecuteContinuation(context.Background(), s, stalePlan, binding, func(context.Context, build.ContinuationPlan, build.ContinuationBinding) error { return nil })
				badBind := binding
				badBind.Claim = "other-claim"
				eMis, errMis := in.ExecuteContinuation(context.Background(), s, planOK, badBind, func(context.Context, build.ContinuationPlan, build.ContinuationBinding) error { return nil })
				eFail, errFail := in.ExecuteContinuation(context.Background(), s, planOK, binding, func(context.Context, build.ContinuationPlan, build.ContinuationBinding) error {
					return errors.New("claim expired")
				})
				runsAfterInvalid := len(w.fx.runIDs())

				w.fx.prov.replace(w.fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "resumed\n"}))
				eOK, errOK := in.ExecuteContinuation(context.Background(), s, planOK, binding, func(context.Context, build.ContinuationPlan, build.ContinuationBinding) error { return nil })
				w.checks["exec_cont"] = []any{eNil, errNil, eStale, errStale, eMis, errMis, eFail, errFail, runsAfterInvalid == runs0, eOK, errOK}
			},
		},
		{
			re: regexp.MustCompile(`^invalid executions refuse without creating a run and valid admission commits the resumed Build$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["exec_cont"].([]any)
				if r[0].(int) == 0 || r[1] == nil || r[2].(int) == 0 || r[3] == nil || r[4].(int) == 0 || r[5] == nil || r[6].(int) == 0 || r[7] == nil || !r[8].(bool) {
					t.Fatalf("invalid ExecuteContinuation did not refuse cleanly: %+v", r)
				}
				if r[9].(int) != 0 || r[10] != nil {
					t.Fatalf("valid ExecuteContinuation failed: exit=%d err=%v", r[9], r[10])
				}
				if got := w.fx.git("show", "HEAD:app.txt"); got != "resumed" {
					t.Fatalf("valid ExecuteContinuation did not commit: %q", got)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a kogen-build repository with a Build stopped as no_progress and another stopped with a different outcome$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				w.fx, w.runID = makeNoProgressBuild(t)
				w.fx2, _ = makeCommitFailed(t)
				w.checks = map[string]any{"other_id": w.fx2.runIDs()[0]}
			},
		},
		{
			re: regexp.MustCompile(`^PrepareCorrection runs on the non-no_progress Build and on a checkout editing a protected or \.kogen path$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				s2, _, _ := w.fx2.session()
				in2 := build.ResumeInput{Deps: w.fx2.deps(nil), Project: w.fx2.root, ID: w.checks["other_id"].(string)}
				runsNon0 := len(w.fx2.runIDs())
				pNon, errNon := in2.PrepareCorrection(context.Background(), s2)

				fxBad, idBad := makeNoProgressBuild(t)
				writeFile(t, filepath.Join(fxBad.root, ".kogen/stray.txt"), "bad\n", 0o644)
				sb, _, _ := fxBad.session()
				inB := build.ResumeInput{Deps: fxBad.deps(nil), Project: fxBad.root, ID: idBad}
				runsBad0 := len(fxBad.runIDs())
				pKogen, errKogen := inB.PrepareCorrection(context.Background(), sb)

				fxProt, idProt := makeNoProgressBuild(t)
				writeFile(t, filepath.Join(fxProt.root, specSteps), "// edited protected\n", 0o644)
				sp, _, _ := fxProt.session()
				inP := build.ResumeInput{Deps: fxProt.deps(nil), Project: fxProt.root, ID: idProt}
				runsProt0 := len(fxProt.runIDs())
				pProt, errProt := inP.PrepareCorrection(context.Background(), sp)

				w.checks["corr_non"] = []any{pNon.HeldReason, errNon, len(w.fx2.runIDs()) == runsNon0}
				w.checks["corr_kogen"] = []any{pKogen.HeldReason, errKogen, len(fxBad.runIDs()) == runsBad0}
				w.checks["corr_prot"] = []any{pProt.HeldReason, errProt, len(fxProt.runIDs()) == runsProt0}
			},
		},
		{
			re: regexp.MustCompile(`^both preparations are refused without creating runs$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				for _, k := range []string{"corr_non", "corr_kogen", "corr_prot"} {
					r := w.checks[k].([]any)
					if r[0].(string) == "" || r[1] == nil || !r[2].(bool) {
						t.Fatalf("%s expected PrepareCorrection refusal without new run: %+v", k, r)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^the no_progress candidate is fixed to fail checks versus fixed to pass checks, and ExecuteCorrection is replayed after landing$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fxRed, idRed := makeNoProgressBuild(t)
				hRed0 := fxRed.head()
				writeFile(t, filepath.Join(fxRed.root, "extra.txt"), "still-red\n", 0o644)
				sr, _, _ := fxRed.session()
				outRed := &build.Outcome{}
				inRed := build.ResumeInput{Deps: fxRed.deps(outRed), Project: fxRed.root, ID: idRed}
				planRed, errPR := inRed.PrepareCorrection(context.Background(), sr)
				if errPR != nil {
					t.Fatalf("PrepareCorrection red: %v", errPR)
				}
				revBefore := fxRed.reviewer.calls
				eRed, errRed := inRed.ExecuteCorrection(context.Background(), sr, planRed)
				w.checks["corr_red"] = []any{eRed, outRed.Error, errRed, fxRed.reviewer.calls == revBefore, fxRed.head() == hRed0}

				hGreen0 := w.fx.head()
				revGreen0 := w.fx.reviewer.calls
				writeFile(t, filepath.Join(w.fx.root, "app.txt"), "green-fix\n", 0o644)
				sg, _, _ := w.fx.session()
				outGreen := &build.Outcome{}
				inGreen := build.ResumeInput{Deps: w.fx.deps(outGreen), Project: w.fx.root, ID: w.runID}
				planGreen, errPG := inGreen.PrepareCorrection(context.Background(), sg)
				if errPG != nil {
					t.Fatalf("PrepareCorrection green: %v", errPG)
				}
				provBefore := len(w.fx.prov.rawRequests())
				eGreen, errGreen := inGreen.ExecuteCorrection(context.Background(), sg, planGreen)
				headAfter := w.fx.head()
				eReplay, errReplay := inGreen.ExecuteCorrection(context.Background(), sg, planGreen)
				verified := false
				for _, id := range w.fx.runIDs() {
					if id != w.runID {
						log, _ := os.ReadFile(filepath.Join(w.fx.root, ".kogen/local/runs", id, "log.jsonl"))
						verified = verified || strings.Contains(string(log), `"event":"pass"`)
					}
				}
				w.checks["corr_green"] = []any{eGreen, errGreen, len(w.fx.prov.rawRequests()) == provBefore, eReplay, errReplay, w.fx.head() == headAfter, headAfter != hGreen0 && w.fx.git("show", "HEAD:app.txt") == "green-fix", w.fx.reviewer.calls > revGreen0, verified}
			},
		},
		{
			re: regexp.MustCompile(`^the failing fix stops as verification/correction_red without review or commit, the passing fix lands without builder rounds, and replay after landing is refused$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				cr := w.checks["corr_red"].([]any)
				se := cr[1].(*sys.Error)
				if cr[0].(int) == 0 || se == nil || se.Class != "verification" || se.Reason != "correction_red" || !cr[3].(bool) || !cr[4].(bool) {
					t.Fatalf("corr_red failed: %+v", cr)
				}
				cg := w.checks["corr_green"].([]any)
				if cg[0].(int) != 0 || cg[1] != nil || !cg[2].(bool) || cg[3].(int) == 0 || cg[4] == nil || !cg[5].(bool) || !cg[6].(bool) || !cg[7].(bool) || !cg[8].(bool) {
					t.Fatalf("corr_green/replay failed: %+v", cg)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a kogen-build repository with a completed BUILDER-REPORTED build_blocked run and implementation edits$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx := newBuildFixture(t)
				fx.prov.then(
					fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}),
					fx.prov.calls("report_blocker", map[string]any{"paths": []string{project.FeaturePath(specSlug)}, "reason": "contradiction", "evidence": "acceptance failed"}),
				)
				exit, outcome, _, _ := fx.runBuild(specSlug)
				if exit == 0 || outcome.Error == nil || outcome.Error.Reason != "build_blocked" {
					t.Fatalf("expected build_blocked, got exit=%d outcome=%+v", exit, outcome)
				}
				w.fx = fx
				w.runID = fx.runIDs()[0]
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^build\.Recover runs with a relative output, an inside-checkout output, an existing output, a non-blocked run, and a drifted candidate$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				snapCheckoutOnly := func(root string) map[string]string {
					m := snapshotCheckout(t, root)
					for k := range m {
						if k == ".kogen/local" || (strings.HasPrefix(k, ".kogen/local/") && k != ".kogen/local/recoveries" && !strings.HasPrefix(k, ".kogen/local/recoveries/")) {
							delete(m, k)
						}
					}
					return m
				}
				s, _, _ := w.fx.session()
				snapBefore := snapCheckoutOnly(w.fx.root)
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				relative := strings.Repeat("../", strings.Count(cwd, "/")) + strings.TrimPrefix(filepath.Join(physical(t, t.TempDir()), "arch"), "/")
				_, eRel := build.Recover(context.Background(), s, build.RecoverInput{Project: w.fx.root, ID: w.runID, Output: relative})
				_, eInside := build.Recover(context.Background(), s, build.RecoverInput{Project: w.fx.root, ID: w.runID, Output: filepath.Join(w.fx.root, "inside-archive")})
				existing := physical(t, t.TempDir())
				_, eExist := build.Recover(context.Background(), s, build.RecoverInput{Project: w.fx.root, ID: w.runID, Output: existing})
				existEntries, _ := os.ReadDir(existing)

				fxNon, idNon := makeStoppedBuilder(t)
				sn, _, _ := fxNon.session()
				_, eNon := build.Recover(context.Background(), sn, build.RecoverInput{Project: fxNon.root, ID: idNon, Output: filepath.Join(physical(t, t.TempDir()), "arch")})

				writeFile(t, filepath.Join(w.fx.root, "app.txt"), "drifted\n", 0o644)
				_, eDrift := build.Recover(context.Background(), s, build.RecoverInput{Project: w.fx.root, ID: w.runID, Output: filepath.Join(physical(t, t.TempDir()), "arch")})
				writeFile(t, filepath.Join(w.fx.root, "app.txt"), "red\n", 0o644)
				snapAfter := snapCheckoutOnly(w.fx.root)

				w.checks["rec_bad"] = map[string]error{
					"rel":    eRel,
					"inside": eInside,
					"exist":  eExist,
					"non":    eNon,
					"drift":  eDrift,
				}
				w.checks["rec_unchanged"] = reflect.DeepEqual(snapBefore, snapAfter) && len(existEntries) == 0
			},
		},
		{
			re: regexp.MustCompile(`^every invalid recovery is refused without altering the checkout$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				if !w.checks["rec_unchanged"].(bool) {
					t.Fatalf("invalid recovery altered the checkout or existing output dir")
				}
				got := w.checks["rec_bad"].(map[string]error)
				for _, k := range []string{"rel", "inside", "exist", "non", "drift"} {
					if got[k] == nil {
						t.Fatalf("invalid recovery %s was unexpectedly accepted", k)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^build\.Recover runs with a new external output directory$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				s, _, _ := w.fx.session()
				w.checks["index_before"], _ = os.ReadFile(filepath.Join(w.fx.root, ".git", "index"))
				arch := filepath.Join(physical(t, t.TempDir()), "recovered")
				_, err := build.Recover(context.Background(), s, build.RecoverInput{Project: w.fx.root, ID: w.runID, Output: arch, KogenVersion: "spec"})
				w.checks["rec_ok"] = []any{err, arch}
			},
		},
		{
			re: regexp.MustCompile(`^the archive holds before, candidate, manifest\.json, correction\.md, context\.md, and run custody, the recovery receipt records cleaned, and only implementation edits are reverted$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["rec_ok"].([]any)
				if r[0] != nil {
					t.Fatalf("Recover failed: %v", r[0])
				}
				arch := r[1].(string)
				for rel, want := range map[string]string{"before/app.txt": "baseline\n", "candidate/app.txt": "red\n"} {
					if got, err := os.ReadFile(filepath.Join(arch, rel)); err != nil || string(got) != want {
						t.Fatalf("archive %s = %q, %v", rel, got, err)
					}
				}
				for _, rel := range []string{"index-at-start", "checkpoint.json", "result.json"} {
					want, _ := os.ReadFile(filepath.Join(w.fx.root, ".kogen/local/runs", w.runID, rel))
					if got, err := os.ReadFile(filepath.Join(arch, rel)); err != nil || !bytes.Equal(got, want) {
						t.Fatalf("archive custody %s differs from the run's: %v", rel, err)
					}
				}
				for _, rel := range []string{"manifest.json", "correction.md", "context.md", "blocker.json", "approval.json"} {
					if _, err := os.Stat(filepath.Join(arch, rel)); err != nil {
						t.Fatalf("archive missing %s: %v", rel, err)
					}
				}
				rcpt, err := os.ReadFile(filepath.Join(w.fx.root, ".kogen/local/recoveries", w.runID+".json"))
				if err != nil || !strings.Contains(string(rcpt), `"state":"cleaned"`) && !strings.Contains(string(rcpt), `"state": "cleaned"`) {
					t.Fatalf("unexpected recovery receipt: err=%v body=%s", err, rcpt)
				}
				gotApp, _ := os.ReadFile(filepath.Join(w.fx.root, "app.txt"))
				if string(gotApp) != "baseline\n" {
					t.Fatalf("app.txt not reverted to baseline: %q", gotApp)
				}
				if _, err := os.Stat(filepath.Join(w.fx.root, project.FeaturePath(specSlug))); err != nil {
					t.Fatalf("protected feature file altered: %v", err)
				}
				if after, err := os.ReadFile(filepath.Join(w.fx.root, ".git", "index")); err != nil || !bytes.Equal(after, w.checks["index_before"].([]byte)) {
					t.Fatalf("Recover rewrote the staged index: %v", err)
				}
				if staged := w.fx.git("diff", "--cached", "--name-only"); staged != "" {
					t.Fatalf("staged index altered by Recover: %q", staged)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a kogen-build repository with an approved pure-removal Intent declaring a one-time proof$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fx := newBuildFixture(t)
				featureRel := project.FeaturePath(specSlug)
				remFeature := "# model: none — pure file removal\n" + specFeature
				greenPath := filepath.Join(fx.aux, "rem-green.ndjson")
				redPath := filepath.Join(fx.aux, "rem-red.ndjson")
				gText, err := buildNDJSON(featureRel, remFeature, "PASSED")
				if err != nil {
					t.Fatal(err)
				}
				rText, err := buildNDJSON(featureRel, remFeature, "FAILED")
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, greenPath, gText, 0o644)
				writeFile(t, redPath, rText, 0o644)
				acceptPath := filepath.Join(fx.aux, "rem-accept.sh")
				writeFile(t, acceptPath, "#!/bin/sh\nif [ ! -e obsolete.txt ]; then cp '"+greenPath+"' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 0; fi\ncp '"+redPath+"' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 1\n", 0o555)
				checkMarker := filepath.Join(fx.aux, "rem-check-ran")
				cfg, _ := project.LoadConfig(fx.root)
				cfg.Acceptance.Run = acceptPath
				cfg.Checks = []project.Check{{Name: "ok", Run: "echo ran >> '" + checkMarker + "'"}}
				writeFile(t, filepath.Join(fx.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
				writeFile(t, filepath.Join(fx.root, "obsolete.txt"), "remove me\n", 0o644)
				fx.git("add", ".kogen/project.yaml", "obsolete.txt")
				fx.git("commit", "-qm", "add obsolete")
				_ = os.Remove(filepath.Join(fx.root, featureRel))
				_ = os.Remove(filepath.Join(fx.root, specSteps))
				intent := "# Remove obsolete\n\nSlug: " + specSlug + "\nModel: not applicable — pure removal\n\nAcceptance:\n\n## One-time proofs\n- obsolete-gone: `test ! -e obsolete.txt`\n"
				writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), intent, 0o644)
				fx.approve(specSlug)
				w.fx = fx
				w.checks = map[string]any{"check_marker": checkMarker, "head0": fx.head(), "remFeature": remFeature}
			},
		},
		{
			re: regexp.MustCompile(`^the proof command fails on the candidate, then passes after the builder removes the target file$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				remFeature := w.checks["remFeature"].(string)
				w.fx.prov.then(
					w.fx.prov.calls(
						"write_file", map[string]any{"path": "app.txt", "content": "still-there\n"},
						"write_file", map[string]any{"path": project.FeaturePath(specSlug), "content": remFeature},
					),
					w.fx.prov.calls("shell", map[string]any{"command": "rm obsolete.txt"}),
				)
				exit, outcome, _, err := w.fx.runBuild(specSlug)
				w.checks["rem"] = []any{exit, outcome.Error, err, len(w.fx.prov.rawRequests())}
			},
		},
		{
			re: regexp.MustCompile(`^the failing proof keeps verification red and the passing proof lands the removal commit$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r := w.checks["rem"].([]any)
				if r[0].(int) != 0 || r[1].(*sys.Error) != nil || r[2] != nil || r[3].(int) != 2 || w.fx.reviewer.calls != 1 || w.fx.head() == w.checks["head0"].(string) {
					t.Fatalf("pure removal failed: %+v reviews=%d", r, w.fx.reviewer.calls)
				}
				if runs, err := os.ReadFile(w.checks["check_marker"].(string)); err != nil || strings.Count(string(runs), "ran") < 2 {
					t.Fatalf("configured check did not run on the start commit and passing pass of the pure removal: %q %v", runs, err)
				}
				if _, err := os.Stat(filepath.Join(w.fx.root, "obsolete.txt")); !os.IsNotExist(err) {
					t.Fatalf("obsolete.txt still present")
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-build binary$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_BUILD_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^invoked with missing mode, unknown mode, missing required flags, cross-mode flags, relative archive, invalid stop-after, and malformed binding JSON$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				dir := physical(t, t.TempDir())
				badBind := filepath.Join(dir, "bad.json")
				writeFile(t, badBind, "{", 0o600)
				goodBind := filepath.Join(dir, "good.json")
				writeFile(t, goodBind, `{"host":"h","claim":"c","attempt":"a","request_revision":"1","request_hash":"h1"}`, 0o600)
				cases := map[string][]string{
					"no_mode":         {},
					"bad_mode":        {"bogus"},
					"no_slug":         {"build", "--project", dir},
					"no_id":           {"resume", "--project", dir},
					"prep_no_id":      {"prepare-continuation", "--project", dir, "--binding", goodBind},
					"no_binding":      {"prepare-continuation", "--project", dir, "--id", "abcdef12"},
					"no_evidence":     {"reconstruct", "--project", dir, "--archive", filepath.Join(dir, "a")},
					"no_archive":      {"reconstruct", "--project", dir, "--evidence", badBind},
					"no_item":         {"reconstruction", "--project", dir},
					"build_with_id":   {"build", "--slug", "s", "--id", "x"},
					"resume_slug":     {"resume", "--id", "x", "--slug", "s"},
					"prep_slug":       {"prepare-continuation", "--id", "x", "--binding", goodBind, "--slug", "s"},
					"recon_slug":      {"reconstruct", "--evidence", badBind, "--archive", filepath.Join(dir, "a"), "--slug", "s"},
					"recon_read_slug": {"reconstruction", "--item", "i", "--slug", "s"},
					"recon_id":        {"reconstruct", "--evidence", badBind, "--archive", filepath.Join(dir, "a"), "--id", "x"},
					"recon_read_id":   {"reconstruction", "--item", "i", "--id", "x"},
					"rel_archive":     {"reconstruct", "--evidence", badBind, "--archive", "relative/dir"},
					"bad_stop_after":  {"reconstruct", "--evidence", badBind, "--archive", filepath.Join(dir, "a"), "--stop-after", "created"},
					"bad_binding":     {"prepare-continuation", "--project", dir, "--id", "abcdef12", "--binding", badBind},
				}
				for name, args := range cases {
					code, out, _ := runCLI(t, w.bin, nil, args...)
					w.checks[name] = []any{code, out}
				}
			},
		},
		{
			re: regexp.MustCompile(`^every invocation exits 2 and emits one JSON envelope with usage/invalid_arguments$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				for name, raw := range w.checks {
					r := raw.([]any)
					var env struct {
						ExitCode int `json:"exit_code"`
						Error    *struct {
							Category string `json:"category"`
							Kind     string `json:"kind"`
						} `json:"error"`
					}
					if err := json.Unmarshal([]byte(r[1].(string)), &env); err != nil {
						t.Fatalf("%s JSON: %v (%s)", name, err, r[1])
					}
					if r[0].(int) != 2 || env.ExitCode != 2 || env.Error == nil || env.Error.Category != "usage" || env.Error.Kind != "invalid_arguments" {
						t.Fatalf("%s unexpected envelope: code=%d env=%+v", name, r[0], env)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-build binary and a stopped native Build checkpoint$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_BUILD_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.fx, w.runID = makeStoppedBuilder(t)
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^prepare-continuation runs on the intact checkout and then after drifting the candidate$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				bindFile := filepath.Join(w.fx.aux, "binding.json")
				writeFile(t, bindFile, `{"host":"h","claim":"c","attempt":"a","request_revision":"1","request_hash":"h1"}`, 0o600)
				o0 := countGitObjects(t, w.fx.root)
				runs0 := len(w.fx.runIDs())
				c1, out1, _ := runCLI(t, w.bin, nil, "prepare-continuation", "--project", w.fx.root, "--id", w.runID, "--binding", bindFile)
				o1 := countGitObjects(t, w.fx.root)
				runs1 := len(w.fx.runIDs())
				writeFile(t, filepath.Join(w.fx.root, "app.txt"), "drifted-cli\n", 0o644)
				c2, out2, _ := runCLI(t, w.bin, nil, "prepare-continuation", "--project", w.fx.root, "--id", w.runID, "--binding", bindFile)
				o2 := countGitObjects(t, w.fx.root)
				runs2 := len(w.fx.runIDs())
				w.checks["pc1"] = []any{c1, out1, o0 == o1 && runs0 == runs1}
				w.checks["pc2"] = []any{c2, out2, o1 == o2 && runs1 == runs2}
			},
		},
		{
			re: regexp.MustCompile(`^intact preparation exits 0 with continuation plan and zero new Git objects, and drifted preparation exits 1 with held_reason and zero new Git objects$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r1, r2 := w.checks["pc1"].([]any), w.checks["pc2"].([]any)
				var e1, e2 struct {
					ExitCode     int                     `json:"exit_code"`
					Continuation *build.ContinuationPlan `json:"continuation"`
					Error        *struct {
						Category string `json:"category"`
					} `json:"error"`
				}
				_ = json.Unmarshal([]byte(r1[1].(string)), &e1)
				_ = json.Unmarshal([]byte(r2[1].(string)), &e2)
				if r1[0].(int) != 0 || !r1[2].(bool) || e1.Continuation == nil || e1.Continuation.HeldReason != "" || e1.Error != nil {
					t.Fatalf("intact prepare-continuation failed: code=%d sameObj=%v out=%s", r1[0], r1[2], r1[1])
				}
				if r2[0].(int) != 1 || !r2[2].(bool) || e2.Continuation == nil || e2.Continuation.HeldReason == "" || e2.Error == nil {
					t.Fatalf("drifted prepare-continuation failed: code=%d sameObj=%v out=%s", r2[0], r2[2], r2[1])
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-build binary and a loopback provider$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_BUILD_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.fx = newBuildFixture(t, func(cfg *project.Config) {
					cfg.Checks = []project.Check{{Name: "ok", Run: "true"}}
				})
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^standalone build runs on an unapproved Intent and then on an approved Intent$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				fxUn := newBuildFixture(t)
				_ = os.Remove(project.ApprovalPath(fxUn.root, specSlug))
				c1, o1, _ := runCLI(t, w.bin, []string{"HOME=" + fxUn.home, "KOGEN_PROVIDER_URL=" + fxUn.prov.srv.URL, "KOGEN_AUTH_URL=" + fxUn.prov.srv.URL}, "build", "--project", fxUn.root, "--slug", specSlug)

				head0 := w.fx.head()
				w.fx.prov.then(
					w.fx.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "cli-built\n"}),
					w.fx.prov.calls("submit_review", map[string]any{"verdict": "approve", "findings": []any{}}),
				)
				envExtra := []string{"HOME=" + w.fx.home, "KOGEN_PROVIDER_URL=" + w.fx.prov.srv.URL, "KOGEN_AUTH_URL=" + w.fx.prov.srv.URL}
				c2, o2, e2 := runCLI(t, w.bin, envExtra, "build", "--project", w.fx.root, "--slug", specSlug)
				w.checks["cli_un"] = []any{c1, o1, len(fxUn.prov.rawRequests())}
				fxCF, idCF := makeCommitFailed(t)
				c3, o3, e3 := runCLI(t, w.bin, []string{"HOME=" + fxCF.home, "KOGEN_PROVIDER_URL=" + fxCF.prov.srv.URL, "KOGEN_AUTH_URL=" + fxCF.prov.srv.URL}, "resume", "--project", fxCF.root, "--id", idCF)
				var resumed struct {
					ExitCode int `json:"exit_code"`
					Error    any `json:"error"`
				}
				if err := json.Unmarshal([]byte(o3), &resumed); err != nil || c3 != 0 || resumed.ExitCode != 0 || resumed.Error != nil {
					t.Fatalf("standalone resume did not emit one JSON envelope: code=%d err=%v out=%s stderr=%s", c3, err, o3, e3)
				}
				w.checks["cli_ok"] = []any{c2, o2, e2, w.fx.head() != head0}
			},
		},
		{
			re: regexp.MustCompile(`^unapproved build exits 5 with intent/not_approved JSON, and approved build exits 0 with branch, tree, checks, and null error$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r1 := w.checks["cli_un"].([]any)
				var e1 struct {
					ExitCode int `json:"exit_code"`
					Error    *struct {
						Category string `json:"category"`
						Kind     string `json:"kind"`
					} `json:"error"`
				}
				if err := json.Unmarshal([]byte(r1[1].(string)), &e1); err != nil || r1[0].(int) != 5 || r1[2].(int) != 0 || e1.ExitCode != 5 || e1.Error == nil || e1.Error.Category != "intent" || e1.Error.Kind != "not_approved" {
					t.Fatalf("unapproved CLI build failed: code=%d provReqs=%d out=%s", r1[0], r1[2], r1[1])
				}
				r2 := w.checks["cli_ok"].([]any)
				var e2 struct {
					ExitCode int                    `json:"exit_code"`
					Branch   string                 `json:"branch"`
					Tree     string                 `json:"tree"`
					Checks   []verify.CommandResult `json:"checks"`
					Error    any                    `json:"error"`
				}
				if err := json.Unmarshal([]byte(r2[1].(string)), &e2); err != nil || r2[0].(int) != 0 || !r2[3].(bool) || e2.ExitCode != 0 || e2.Branch != "main" || w.fx.strippedTree(e2.Tree, specSlug) != w.fx.git("rev-parse", "HEAD^{tree}") || len(e2.Checks) != 1 || e2.Checks[0].Name != "ok" || e2.Checks[0].Status != 0 || e2.Error != nil {
					t.Fatalf("approved CLI build failed: code=%d advanced=%v out=%s stderr=%s", r2[0], r2[3], r2[1], r2[2])
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-build binary and a Problem20 reconstruction checkout$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_BUILD_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^reconstruct runs with each invalid evidence condition and reconstruction runs on an unrecorded item$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				cloneEv := func(base map[string]any) map[string]any {
					b, _ := json.Marshal(base)
					var m map[string]any
					_ = json.Unmarshal(b, &m)
					return m
				}
				muts := map[string]func(map[string]any){
					"wrong_version":    func(ev map[string]any) { ev["queue_item"].(map[string]any)["version"] = 19 },
					"wrong_obligation": func(ev map[string]any) { ev["obligation"] = "Problem21" },
					"wrong_request": func(ev map[string]any) {
						ev["request"].(map[string]any)["revision"] = 2
						ev["current_request"].(map[string]any)["revision"] = 2
					},
					"custody_absent": func(ev map[string]any) { delete(ev, "custody") },
					"second_receipt_sha": func(ev map[string]any) {
						builds := ev["prior"].(map[string]any)["builds"].([]any)
						second := map[string]any{}
						for k, v := range builds[0].(map[string]any) {
							second[k] = v
						}
						second["id"], second["copy_sha256"] = "bld-old-2", strings.Repeat("f", 64)
						ev["prior"].(map[string]any)["builds"] = append(builds, second)
					},
					"claim_text":        func(ev map[string]any) { ev["claims"] = map[string]any{"landed": "yes"} },
					"claim_number":      func(ev map[string]any) { ev["claims"] = map[string]any{"deployed": 1} },
					"claim_list":        func(ev map[string]any) { ev["claims"] = map[string]any{"accepted": []any{"a"}} },
					"claim_object":      func(ev map[string]any) { ev["claims"] = map[string]any{"checks": map[string]any{"a": 1}} },
					"claim_after_none":  func(ev map[string]any) { ev["claims"] = map[string]any{"a": false, "b": "", "c": true} },
					"wrong_item":        func(ev map[string]any) { ev["queue_item"].(map[string]any)["id"] = "other-item" },
					"external_effect":   func(ev map[string]any) { ev["effects"].(map[string]any)["external"] = "sent" },
					"owners_absent":     func(ev map[string]any) { delete(ev, "owners") },
					"published":         func(ev map[string]any) { ev["effects"].(map[string]any)["publication"] = "published" },
					"live_owner":        func(ev map[string]any) { ev["owners"] = []any{map[string]any{"name": "worker-1"}} },
					"not_revoked":       func(ev map[string]any) { ev["custody"].(map[string]any)["revoked"] = false },
					"request_drift":     func(ev map[string]any) { ev["current_request"].(map[string]any)["revision"] = 4 },
					"request_sha_drift": func(ev map[string]any) { ev["current_request"].(map[string]any)["sha256"] = strings.Repeat("e", 64) },
					"head_mismatch":     func(ev map[string]any) { ev["baseline"].(map[string]any)["head"] = strings.Repeat("0", 40) },
					"bad_receipt_sha": func(ev map[string]any) {
						ev["prior"].(map[string]any)["builds"].([]any)[0].(map[string]any)["copy_sha256"] = strings.Repeat("f", 64)
					},
					"truthy_claim": func(ev map[string]any) { ev["claims"] = map[string]any{"reused_gates": true} },
				}
				for name, fn := range muts {
					checkout, evPath, archPath, _, baseEv := makeP20Fixture(t)
					ev := cloneEv(baseEv)
					fn(ev)
					b, _ := json.Marshal(ev)
					writeFile(t, evPath, string(b), 0o600)
					c, out, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", checkout, "--evidence", evPath, "--archive", archPath)
					_, archErr := os.Stat(archPath)
					_, recErr := os.Stat(filepath.Join(checkout, ".kogen/local/reconstructions"))
					w.checks[name] = []any{c, out, os.IsNotExist(archErr), os.IsNotExist(recErr)}
				}
				checkout, _, _, _, _ := makeP20Fixture(t)
				ca, outa, _ := runCLI(t, w.bin, nil, "reconstruction", "--project", checkout, "--item", p20Item)
				w.checks["absent"] = []any{ca, outa}
			},
		},
		{
			re: regexp.MustCompile(`^every invalid reconstruct exits 1 with state held, non-null error, and writes no archive or record, and unrecorded readback exits 1 with state absent$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				for name, raw := range w.checks {
					r := raw.([]any)
					var env struct {
						ExitCode       int                   `json:"exit_code"`
						Reconstruction *build.Reconstruction `json:"reconstruction"`
						Error          any                   `json:"error"`
					}
					if err := json.Unmarshal([]byte(r[1].(string)), &env); err != nil {
						t.Fatalf("%s JSON: %v", name, err)
					}
					if name == "absent" {
						if r[0].(int) != 1 || env.Reconstruction == nil || env.Reconstruction.State != "absent" {
							t.Fatalf("absent failed: %+v", env)
						}
						continue
					}
					if r[0].(int) != 1 || env.Error == nil || env.Reconstruction == nil || env.Reconstruction.State != "held" || env.Reconstruction.Reason == "" || env.Reconstruction.Owner == "" || env.Reconstruction.NextAction == "" || !r[2].(bool) || !r[3].(bool) {
						t.Fatalf("%s expected held with reason/owner/next_action and no archive/record: code=%d noArch=%v noRec=%v env=%+v", name, r[0], r[2], r[3], env)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-build binary and a valid Problem20 reconstruction fixture$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_BUILD_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.p20Root, w.p20Ev, w.p20Arch, w.p20Head, _ = makeP20Fixture(t)
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^reconstruct runs with --stop-after preserved, then --stop-after fenced, then to completion, then replays identical evidence, then runs with modified evidence$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				c1, o1, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", w.p20Root, "--evidence", w.p20Ev, "--archive", w.p20Arch, "--stop-after", "preserved")
				recDir := filepath.Join(w.p20Root, ".kogen/local/reconstructions")
				recEntries1, _ := os.ReadDir(recDir)
				c2, o2, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", w.p20Root, "--evidence", w.p20Ev, "--archive", w.p20Arch, "--stop-after", "fenced")
				recEntries2, _ := os.ReadDir(recDir)
				c3, o3, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", w.p20Root, "--evidence", w.p20Ev, "--archive", w.p20Arch)
				ignoredArch := filepath.Join(filepath.Dir(w.p20Arch), "ignored-arch")
				c4, o4, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", w.p20Root, "--evidence", w.p20Ev, "--archive", ignoredArch)
				_, ignoredErr := os.Stat(ignoredArch)
				recSnapBefore := snapshotCheckout(t, recDir)
				modEv := filepath.Join(filepath.Dir(w.p20Ev), "evidence-mod.json")
				raw, _ := os.ReadFile(w.p20Ev)
				writeFile(t, modEv, string(raw)+" ", 0o600)
				dupArch := filepath.Join(filepath.Dir(w.p20Arch), "dup-arch")
				c5, o5, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", w.p20Root, "--evidence", modEv, "--archive", dupArch)
				_, dupErr := os.Stat(dupArch)
				recSnapAfter := snapshotCheckout(t, recDir)
				w.checks["p1"] = []any{c1, o1, len(recEntries1) > 0}
				w.checks["p2"] = []any{c2, o2, len(recEntries2) > 0}
				w.checks["p3"] = []any{c3, o3}
				w.checks["p4"] = []any{c4, o4, os.IsNotExist(ignoredErr)}
				w.checks["p5"] = []any{c5, o5, os.IsNotExist(dupErr) && reflect.DeepEqual(recSnapBefore, recSnapAfter)}
			},
		},
		{
			re: regexp.MustCompile(`^stopped phases exit 1 as interrupted, completion exits 0 as created with archive, unique generation, one attempt and wake, pending gates, and not_observed outcomes$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				decode := func(key string) (int, build.Reconstruction) {
					r := w.checks[key].([]any)
					var env struct {
						Reconstruction build.Reconstruction `json:"reconstruction"`
					}
					if err := json.Unmarshal([]byte(r[1].(string)), &env); err != nil {
						t.Fatalf("%s JSON: %v", key, err)
					}
					return r[0].(int), env.Reconstruction
				}
				c1, r1 := decode("p1")
				c2, r2 := decode("p2")
				c3, r3 := decode("p3")
				if c1 != 1 || r1.State != "interrupted" || !w.checks["p1"].([]any)[2].(bool) || c2 != 1 || r2.State != "interrupted" || !w.checks["p2"].([]any)[2].(bool) || r2.Generation == nil {
					t.Fatalf("stopped phases unexpected: c1=%d r1=%+v c2=%d r2=%+v", c1, r1, c2, r2)
				}
				if r1.Generation != nil {
					t.Fatalf("the preserved stop already fenced a generation: %+v", r1.Generation)
				}
				if evidence, _ := os.ReadFile(w.p20Ev); string(evidence) == "" {
					t.Fatal("no evidence file")
				} else if kept, _ := os.ReadFile(filepath.Join(w.p20Arch, "evidence.json")); !bytes.Equal(kept, evidence) {
					t.Fatalf("archive evidence.json differs from the evidence")
				}
				if kept, _ := os.ReadFile(filepath.Join(w.p20Arch, "receipts/01-prior-receipt.json")); string(kept) != "{\"receipt\":1}\n" {
					t.Fatalf("archive receipt differs from the retained one: %q", kept)
				}
				if c3 != 0 || r3.State != "created" || r3.Generation == nil || r3.Generation.Old != "gen-old" || r3.Generation.New == "" || r3.Generation.New == r3.Generation.Old || r3.Wakes[0].Attempt != r3.Attempts[0].ID || len(r3.Attempts) != 1 || len(r3.Wakes) != 1 {
					t.Fatalf("created unexpected: c3=%d r3=%+v", c3, r3)
				}
				if r3.Gates == nil || *r3.Gates != (build.ReconGates{Admission: "pending", Shape: "pending", Build: "pending", Checks: "pending", Review: "pending"}) || r3.Landing != "not_observed" || r3.Deployment != "not_observed" || r3.Acceptance != "not_observed" {
					t.Fatalf("gates/outcomes unexpected: %+v", r3)
				}
				for _, rel := range []string{"evidence.json", "manifest.json", "receipts/01-prior-receipt.json"} {
					if _, err := os.Stat(filepath.Join(w.p20Arch, rel)); err != nil {
						t.Fatalf("archive missing %s: %v", rel, err)
					}
				}
				w.checks["created_rec"] = r3
			},
		},
		{
			re: regexp.MustCompile(`^identical replay exits 0 with the exact same attempt and wake, while differing evidence exits 1 as held without altering the durable record$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				r3 := w.checks["created_rec"].(build.Reconstruction)
				p4 := w.checks["p4"].([]any)
				var env4 struct {
					Reconstruction build.Reconstruction `json:"reconstruction"`
				}
				_ = json.Unmarshal([]byte(p4[1].(string)), &env4)
				if p4[0].(int) != 0 || !p4[2].(bool) || len(env4.Reconstruction.Attempts) != 1 || env4.Reconstruction.Attempts[0].ID != r3.Attempts[0].ID || env4.Reconstruction.Wakes[0].ID != r3.Wakes[0].ID {
					t.Fatalf("replay differed: code=%d noExtraArch=%v rec=%+v", p4[0], p4[2], env4.Reconstruction)
				}
				p5 := w.checks["p5"].([]any)
				var env5 struct {
					Reconstruction build.Reconstruction `json:"reconstruction"`
				}
				_ = json.Unmarshal([]byte(p5[1].(string)), &env5)
				if p5[0].(int) != 1 || env5.Reconstruction.State != "held" || !p5[2].(bool) {
					t.Fatalf("duplicate differing evidence expected held without altering records: code=%d intact=%v rec=%+v", p5[0], p5[2], env5.Reconstruction)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-build binary with a created reconstruction and an interrupted reconstruction whose archive is tampered$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_BUILD_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.checks = map[string]any{}
				cRoot, cEv, cArch, _, _ := makeP20Fixture(t)
				c, out, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", cRoot, "--evidence", cEv, "--archive", cArch)
				if c != 0 {
					t.Fatalf("seed created reconstruction failed: %d %s", c, out)
				}
				w.checks["cRoot"] = cRoot

				tRoot, tEv, tArch, _, _ := makeP20Fixture(t)
				cT, outT, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", tRoot, "--evidence", tEv, "--archive", tArch, "--stop-after", "preserved")
				if cT != 1 {
					t.Fatalf("seed interrupted reconstruction failed: %d %s", cT, outT)
				}
				writeFile(t, filepath.Join(tArch, "evidence.json"), `{"tampered":true}`, 0o600)
				for _, rel := range []string{"receipts/01-prior-receipt.json", "manifest.json"} {
					root, ev, arch, _, _ := makeP20Fixture(t)
					if code, out, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", root, "--evidence", ev, "--archive", arch, "--stop-after", "preserved"); code != 1 {
						t.Fatalf("seed interrupted reconstruction failed: %d %s", code, out)
					}
					writeFile(t, filepath.Join(arch, rel), `{"tampered":true}`, 0o600)
					code, out, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", root, "--evidence", ev, "--archive", arch)
					kept, _ := os.ReadFile(filepath.Join(arch, rel))
					if code != 1 || !strings.Contains(out, `"held"`) || string(kept) != `{"tampered":true}` {
						t.Fatalf("tampered %s was not held: %d %s", rel, code, out)
					}
				}
				w.checks["tRoot"] = tRoot
				w.checks["tEv"] = tEv
				w.checks["tArch"] = tArch
			},
		},
		{
			re: regexp.MustCompile(`^reconstruction reads the created item and reconstruct resumes the tampered interrupted item$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				cRoot := w.checks["cRoot"].(string)
				beforeSnap := snapshotCheckout(t, cRoot)
				c1, o1, _ := runCLI(t, w.bin, nil, "reconstruction", "--project", cRoot, "--item", p20Item)
				afterSnap := snapshotCheckout(t, cRoot)
				w.checks["readback"] = []any{c1, o1, reflect.DeepEqual(beforeSnap, afterSnap)}

				tArch := w.checks["tArch"].(string)
				c2, o2, _ := runCLI(t, w.bin, nil, "reconstruct", "--project", w.checks["tRoot"].(string), "--evidence", w.checks["tEv"].(string), "--archive", tArch)
				gotTampered, _ := os.ReadFile(filepath.Join(tArch, "evidence.json"))
				w.checks["tampered"] = []any{c2, o2, string(gotTampered) == `{"tampered":true}`}
			},
		},
		{
			re: regexp.MustCompile(`^readback exits 0 with the created report without modifying checkout files or reconstruction records, and tampered resume exits 1 as held without overwriting the archive$`),
			fn: func(t *testing.T, w *buildWorld, st gherkinStep, m []string) {
				rb := w.checks["readback"].([]any)
				var e1 struct {
					Reconstruction build.Reconstruction `json:"reconstruction"`
				}
				_ = json.Unmarshal([]byte(rb[1].(string)), &e1)
				if rb[0].(int) != 0 || !rb[2].(bool) || e1.Reconstruction.State != "created" || len(e1.Reconstruction.Attempts) != 1 {
					t.Fatalf("readback failed: code=%d sameFiles=%v out=%s", rb[0], rb[2], rb[1])
				}
				tr := w.checks["tampered"].([]any)
				var e2 struct {
					Reconstruction build.Reconstruction `json:"reconstruction"`
				}
				_ = json.Unmarshal([]byte(tr[1].(string)), &e2)
				if tr[0].(int) != 1 || e2.Reconstruction.State != "held" || !tr[2].(bool) {
					t.Fatalf("tampered resume failed: code=%d keptTampered=%v out=%s", tr[0], tr[2], tr[1])
				}
			},
		},
	}
}

func toolOutputs(t *testing.T, request []byte) string {
	t.Helper()
	var body struct {
		Input []struct {
			Type   string `json:"type"`
			Output any    `json:"output"`
		} `json:"input"`
	}
	if err := json.Unmarshal(request, &body); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, item := range body.Input {
		if item.Type == "function_call_output" {
			b, _ := json.Marshal(item.Output)
			out.Write(b)
		}
	}
	return out.String()
}

func screenProtected(t *testing.T, checkpoint string) []string {
	t.Helper()
	var doc struct {
		State struct {
			Screen struct {
				Protected []string `json:"protected"`
			} `json:"screen"`
		} `json:"state"`
	}
	if err := json.Unmarshal([]byte(checkpoint), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.State.Screen.Protected
}

type designScript struct {
	screen bool
	plain  bool
	rounds []string
}

func runDesignBuild(t *testing.T, script designScript) (int, *build.Outcome, *buildFixture, *fakeExtBuilder) {
	t.Helper()
	fx := newBuildFixture(t)
	if script.screen {
		writeFile(t, filepath.Join(fx.root, "scripts/screen"), "#!/bin/sh\nexit 0\n", 0o755)
		fx.git("add", "scripts/screen")
		fx.git("commit", "-qm", "screen setup")
	}
	cited := filepath.Join(fx.root, ".kogen/local/knowledge/cited/home.png")
	writeFile(t, cited, pngBytes(t, 4), 0o644)
	capFile := filepath.Join(fx.aux, "home-cap.png")
	writeFile(t, capFile, pngBytes(t, 2), 0o644)
	red := filepath.Join(fx.aux, "red.ndjson")
	redText, err := buildNDJSON(project.FeaturePath(specSlug), specFeature, "FAILED")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, red, redText, 0o644)
	capScript := filepath.Join(fx.aux, "accept-cap.sh")
	writeFile(t, capScript, "#!/bin/sh\nif [ -n \"$KOGEN_CAPTURE_DIR\" ]; then mkdir -p \"$KOGEN_CAPTURE_DIR\" && cp '"+capFile+"' \"$KOGEN_CAPTURE_DIR/home.png\"; fi\nif grep -qx baseline app.txt; then cp '"+red+"' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 1; fi\ncp '"+sharedGreen+"' \"$KOGEN_ACCEPTANCE_REPORT\"\n", 0o755)
	cfg, _ := project.LoadConfig(fx.root)
	if !script.plain {
		cfg.Acceptance.Run = capScript
	}
	writeFile(t, filepath.Join(fx.root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
	writeFile(t, filepath.Join(fx.root, ".kogen/models.yaml"), "models:\n  build: {executor: claude-code, model: m, effort: low}\n  review: {provider: chatgpt, model: m, effort: low}\n", 0o644)
	fx.git("add", ".kogen/project.yaml", ".kogen/models.yaml")
	fx.git("commit", "-qm", "ext design")
	intent := "# Ext Design\n\nSlug: " + specSlug + "\nModel: not applicable — d\n\nAcceptance:\n- " + project.FeaturePath(specSlug) + "\n- " + specSteps + "\n\n```kogen-design-reference\n[{\"file\":\"home.png\",\"sha256\":\"abc\",\"governs\":\"layout\",\"capture\":\"home.png\"}]\n```\n"
	if script.plain {
		intent = intent[:strings.Index(intent, "\n```kogen-design-reference")]
	}
	writeFile(t, filepath.Join(fx.root, project.IntentMDPath(specSlug)), intent, 0o644)
	fx.approve(specSlug)

	ext := &fakeExtBuilder{t: t}
	for _, kind := range script.rounds {
		ext.rounds = append(ext.rounds, func(in executor.Input, emit executor.Sink) executor.RoundResult {
			ext.inputs = append(ext.inputs, fmt.Sprintf("%+v", in))
			read := func(path string) {
				emit(map[string]any{"event": "executor_tool", "name": "Read", "arguments": map[string]any{"file_path": path}, "denied": false, "result_error": false})
			}
			kept := func() string {
				found := ""
				for _, line := range strings.Split(fmt.Sprintf("%+v", in), "\n") {
					if i := strings.Index(line, "kept capture: "); i >= 0 {
						found = strings.Fields(line[i+len("kept capture: "):])[0]
					}
				}
				if found == "" {
					t.Fatalf("no kept capture named: %+v", in)
				}
				return strings.TrimRight(found, "}]\"")
			}
			switch kind {
			case "red":
				writeFile(t, filepath.Join(fx.root, "app.txt"), "red\n", 0o644)
				emit(map[string]any{"event": "executor_tool", "name": "Write", "denied": false, "result_error": false})
			case "edit", "edit2":
				writeFile(t, filepath.Join(fx.root, "app.txt"), kind+"\n", 0o644)
				emit(map[string]any{"event": "executor_tool", "name": "Write", "denied": false, "result_error": false})
			case "picture":
				read(cited)
			case "capture":
				read(kept())
			case "both":
				read(cited)
				read(kept())
			}
			return executor.RoundResult{Ending: executor.EndFinish, Structured: json.RawMessage(`{"summary":"` + kind + `"}`)}
		})
	}
	exit, outcome, _, _ := fx.runBuild(specSlug, func(in *build.Input) {
		in.External = func(project.Role) (executor.Executor, error) { return ext, nil }
	})
	return exit, outcome, fx, ext
}

func verifyProseTags(t *testing.T, scenarios []gherkinScenario) {
	t.Helper()
	tagRe := regexp.MustCompile(`@[A-Z]+-[0-9]+`)
	proseTags := map[string]bool{}
	entries, err := os.ReadDir("prose")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join("prose", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range tagRe.FindAllString(string(b), -1) {
			proseTags[tag] = true
		}
	}
	featTags := map[string]bool{}
	for _, sc := range scenarios {
		for _, tag := range sc.tags {
			featTags[tag] = true
		}
	}
	for tag := range proseTags {
		if !featTags[tag] {
			t.Errorf("prose tag %s has no scenario", tag)
		}
	}
	for tag := range featTags {
		if !proseTags[tag] {
			t.Errorf("scenario tag %s has no prose section", tag)
		}
	}
}

func TestLivingSpec(t *testing.T) {
	scenarios, err := loadAllFeatures("features")
	if err != nil {
		t.Fatal(err)
	}
	if len(scenarios) != 23 {
		t.Fatalf("expected 23 living spec scenarios, got %d", len(scenarios))
	}
	verifyProseTags(t, scenarios)
	bindings := makeBindings()
	hit := make([]atomic.Bool, len(bindings))
	t.Run("scenarios", func(t *testing.T) {
		for _, sc := range scenarios {
			sc := sc
			t.Run(sc.file+"/"+sc.name, func(t *testing.T) {
				t.Parallel()
				w := &buildWorld{}
				runScenarioSteps(t, sc, w, bindings, hit)
			})
		}
	})
	for i := range bindings {
		if !hit[i].Load() {
			t.Errorf("unused step binding %d: %s", i, bindings[i].re.String())
		}
	}
}
