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
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	fixtureSlug    = "fixture"
	fixtureFeature = "Feature: Fixture\n  Scenario: Passes\n    Given the fixture is ready\n    Then the fixture passes\n"
	fixtureSteps   = "features/steps/fixture_steps.js"
)

type driverSpec struct {
	BaseFiles   map[string]string `json:"base_files"`
	IntentExtra string            `json:"intent_extra"`
	Rounds      []roundSpec       `json:"rounds"`
	Inspect     []string          `json:"inspect"`
}

type roundSpec struct {
	Calls []toolCallSpec `json:"calls"`
}

type toolCallSpec struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type goalPass struct {
	Pass  int      `json:"pass"`
	Unmet []string `json:"unmet"`
}

type driverResult struct {
	ExitCode       int               `json:"exit_code"`
	Err            string            `json:"err"`
	Stdout         string            `json:"stdout"`
	Stderr         string            `json:"stderr"`
	Outcome        string            `json:"outcome"`
	ErrorCategory  string            `json:"error_category"`
	ErrorKind      string            `json:"error_kind"`
	ErrorMessage   string            `json:"error_message"`
	HeadBefore     string            `json:"head_before"`
	HeadAfter      string            `json:"head_after"`
	Requests       []string          `json:"requests"`
	GoalPasses     []goalPass        `json:"goal_passes"`
	CommittedFiles map[string]string `json:"committed_files"`
	WorktreeFiles  map[string]string `json:"worktree_files"`
}

type stubReviewer struct{}

func (stubReviewer) Review(_ context.Context, b *build.Attempt, pass verify.Pass) (build.Approved, error) {
	b.Review++
	record := build.ReviewRecord{N: b.Review, Verdict: "approve", Findings: []map[string]any{}, Tree: pass.Tree}
	b.LastReview = &record
	b.Track()
	b.Run.Write(review.File(record.N), map[string]any{
		"verdict": "approve", "findings": []any{}, "tree": pass.Tree, "stub": "no independent review ran",
	})
	b.Run.Event(map[string]any{
		"event": "review", "review": record.N, "pass": pass.N, "tree": pass.Tree,
		"verdict": "approve", "findings": []any{}, "stub": "no independent review ran",
	})
	return build.Approved{Pass: pass, Review: record}, nil
}

func (stubReviewer) Resume(context.Context, *build.Attempt) (build.Approved, error) {
	return build.Approved{}, core.ResumeRefused("no reviewer is available to continue this review")
}

type scriptedProvider struct {
	mu       sync.Mutex
	rounds   []roundSpec
	next     int
	requests []string
	ids      atomic.Int64
}

func (p *scriptedProvider) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path != "/v1/responses" {
		http.NotFound(w, r)
		return
	}
	p.mu.Lock()
	p.requests = append(p.requests, extractInputText(body))
	var round roundSpec
	hasRound := p.next < len(p.rounds)
	if hasRound {
		round = p.rounds[p.next]
	}
	p.next++
	p.mu.Unlock()
	if !hasRound {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "req-driver")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, mustJSON(map[string]any{
			"error": map[string]any{"code": "invalid_request_error", "message": "scripted provider exhausted", "type": "invalid_request_error"},
		}))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Request-Id", "req-driver")
	for i, c := range round.Calls {
		argsJSON, _ := json.Marshal(c.Args)
		id := p.ids.Add(1)
		item := map[string]any{
			"type":      "function_call",
			"id":        fmt.Sprintf("function-%d", id),
			"call_id":   fmt.Sprintf("call-%d", id),
			"name":      c.Name,
			"arguments": string(argsJSON),
		}
		_, _ = io.WriteString(w, "data: "+mustJSON(map[string]any{"type": "response.output_item.done", "output_index": i, "item": item})+"\n\n")
	}
	_, _ = io.WriteString(w, "data: "+mustJSON(map[string]any{
		"type": "response.completed",
		"response": map[string]any{
			"usage": map[string]any{
				"input_tokens":          1,
				"input_tokens_details":  map[string]any{"cached_tokens": 0},
				"output_tokens":         1,
				"output_tokens_details": map[string]any{"reasoning_tokens": 0},
			},
		},
	})+"\n\n")
}

func extractInputText(body []byte) string {
	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	items, _ := req["input"].([]any)
	var parts []string
	for _, it := range items {
		m, _ := it.(map[string]any)
		switch content := m["content"].(type) {
		case string:
			if content != "" {
				parts = append(parts, content)
			}
		case []any:
			for _, block := range content {
				bm, _ := block.(map[string]any)
				if text, ok := bm["text"].(string); ok && text != "" {
					parts = append(parts, text)
				}
			}
		}
		if out, ok := m["output"].(string); ok && out != "" {
			parts = append(parts, out)
		}
	}
	return strings.Join(parts, "\n")
}

func mustJSON(v any) string {
	b, err := core.EncodeJSON(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func isolatedEnv(extra ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	out = append(out, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	return append(out, extra...)
}

func runGit(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, string(out))
	}
	return string(out), nil
}

func writeFile(path, content string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), mode)
}

func greenReport(feature, text string) (string, error) {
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
		lines[i] = mustJSON(e)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func runDriver(ctx context.Context, spec driverSpec) (driverResult, error) {
	tmp, err := os.MkdirTemp("", "kogen-comments-driver-")
	if err != nil {
		return driverResult{}, err
	}
	defer os.RemoveAll(tmp)
	tmp, err = filepath.EvalSymlinks(tmp)
	if err != nil {
		return driverResult{}, err
	}

	root := filepath.Join(tmp, "repo")
	home := filepath.Join(tmp, "home")
	aux := filepath.Join(tmp, "aux")
	hooks := filepath.Join(tmp, "hooks")
	for _, d := range []string{root, home, aux, hooks} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return driverResult{}, err
		}
	}

	gitEnv := isolatedEnv()
	if _, err := runGit(root, gitEnv, "init", "-q", "--initial-branch=main"); err != nil {
		return driverResult{}, err
	}
	quotedHooks := strings.NewReplacer("\\", "\\\\", `"`, `\"`).Replace(hooks)
	cfgFile, err := os.OpenFile(filepath.Join(root, ".git", "config"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return driverResult{}, err
	}
	_, werr := fmt.Fprintf(cfgFile, "[user]\n\tname = Kogen Driver\n\temail = kogen-driver@example.invalid\n[commit]\n\tgpgsign = false\n[core]\n\thooksPath = \"%s\"\n", quotedHooks)
	cerr := cfgFile.Close()
	if werr != nil {
		return driverResult{}, werr
	}
	if cerr != nil {
		return driverResult{}, cerr
	}

	report, err := greenReport(project.FeaturePath(fixtureSlug), fixtureFeature)
	if err != nil {
		return driverResult{}, err
	}
	reportPath := filepath.Join(aux, "green.ndjson")
	if err := writeFile(reportPath, report, 0o644); err != nil {
		return driverResult{}, err
	}
	acceptPath := filepath.Join(aux, "accept.sh")
	acceptScript := "#!/bin/sh\ncp '" + reportPath + "' \"$KOGEN_ACCEPTANCE_REPORT\"\n"
	if err := writeFile(acceptPath, acceptScript, 0o755); err != nil {
		return driverResult{}, err
	}

	if err := writeFile(filepath.Join(root, "README.md"), "# Fixture\n", 0o644); err != nil {
		return driverResult{}, err
	}
	if err := writeFile(filepath.Join(root, "app.txt"), "baseline\n", 0o644); err != nil {
		return driverResult{}, err
	}
	if err := writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n", 0o644); err != nil {
		return driverResult{}, err
	}
	cfg := &project.Config{Acceptance: &project.Acceptance{Run: acceptPath, StepsDir: "features/steps"}}
	if err := writeFile(filepath.Join(root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644); err != nil {
		return driverResult{}, err
	}
	for rel, content := range spec.BaseFiles {
		if err := writeFile(filepath.Join(root, rel), content, 0o644); err != nil {
			return driverResult{}, err
		}
	}
	if _, err := runGit(root, gitEnv, "add", "-A"); err != nil {
		return driverResult{}, err
	}
	if _, err := runGit(root, gitEnv, "commit", "-qm", "fixture baseline"); err != nil {
		return driverResult{}, err
	}
	headBeforeOut, err := runGit(root, gitEnv, "rev-parse", "HEAD")
	if err != nil {
		return driverResult{}, err
	}
	headBefore := strings.TrimSpace(headBeforeOut)

	extra := ""
	if spec.IntentExtra != "" {
		extra = "\n" + strings.TrimSpace(spec.IntentExtra) + "\n"
	}
	intentBody := "# Update the fixture\n\nSlug: fixture\nModel: not applicable — fixture\n\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n- " + fixtureSteps + "\n" + extra + "\n## Tests\n- fixture behavior: acceptance scenario (existing)\n\n## Source comparison\n- addressed: fixture update; source request; contract Tests.\n\n## Feasibility\n- none\n"
	if err := writeFile(filepath.Join(root, project.IntentMDPath(fixtureSlug)), intentBody, 0o644); err != nil {
		return driverResult{}, err
	}
	if err := writeFile(filepath.Join(root, project.FeaturePath(fixtureSlug)), fixtureFeature, 0o644); err != nil {
		return driverResult{}, err
	}
	if err := writeFile(filepath.Join(root, fixtureSteps), "module.exports = {};\n", 0o644); err != nil {
		return driverResult{}, err
	}
	loadedCfg, err := project.LoadConfig(root)
	if err != nil {
		return driverResult{}, err
	}
	baseline, err := project.Baseline(root, fixtureSlug, loadedCfg)
	if err != nil {
		return driverResult{}, err
	}
	if err := project.WriteApproval(root, project.Approval{
		Slug:       fixtureSlug,
		SHA256:     project.Hash(root, baseline),
		Base:       headBefore,
		Approver:   "Kogen Driver <kogen-driver@example.invalid>",
		ApprovedAt: "2026-12-27T00:00:00Z",
	}); err != nil {
		return driverResult{}, err
	}

	credDir := filepath.Join(home, ".kogen", "credentials")
	if err := os.MkdirAll(credDir, 0o700); err != nil {
		return driverResult{}, err
	}
	creds, _ := json.Marshal(map[string]any{
		"client_id":     "oaiapp_fake",
		"access_token":  "fake-access-token",
		"refresh_token": "fake-refresh-token",
		"expires_at":    time.Now().Unix() + 86400,
		"scope":         "openid",
		"email":         "driver@example.invalid",
	})
	if err := os.WriteFile(filepath.Join(credDir, "chatgpt.json"), creds, 0o600); err != nil {
		return driverResult{}, err
	}

	prov := &scriptedProvider{rounds: spec.Rounds}
	srv := httptest.NewServer(http.HandlerFunc(prov.serve))
	defer srv.Close()

	sessEnv := isolatedEnv("HOME="+home, "KOGEN_PROVIDER_URL="+srv.URL, "KOGEN_AUTH_URL="+srv.URL)
	s := sys.NewWith(sessEnv, root)
	var stdout, stderr bytes.Buffer
	s.Stdout, s.Stderr = &stdout, &stderr

	outcome := build.Outcome{}
	deps := build.Deps{
		Client:   &provider.Client{Cache: provider.NewCache(nil), Version: "kogen-driver"},
		Tools:    verify.Tools{},
		Reviewer: stubReviewer{},
		Outcome:  &outcome,
	}
	exitCode, buildErr := build.Build(ctx, s, build.Input{Deps: deps, Project: root, Slug: fixtureSlug})

	headAfterOut, err := runGit(root, gitEnv, "rev-parse", "HEAD")
	if err != nil {
		return driverResult{}, err
	}

	res := driverResult{
		ExitCode:       exitCode,
		Stdout:         stdout.String(),
		Stderr:         stderr.String(),
		HeadBefore:     headBefore,
		HeadAfter:      strings.TrimSpace(headAfterOut),
		Requests:       prov.requests,
		GoalPasses:     []goalPass{},
		CommittedFiles: map[string]string{},
		WorktreeFiles:  map[string]string{},
	}
	if buildErr != nil {
		res.Err = buildErr.Error()
	}
	if outcome.Error != nil {
		res.ErrorCategory = outcome.Error.Class
		res.ErrorKind = outcome.Error.Reason
		res.ErrorMessage = outcome.Error.Detail
	}

	runsDir := filepath.Join(root, ".kogen/local/runs")
	if entries, rerr := os.ReadDir(runsDir); rerr == nil && len(entries) == 1 {
		runDir := filepath.Join(runsDir, entries[0].Name())
		if raw, err := os.ReadFile(filepath.Join(runDir, "result.json")); err == nil {
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				res.Outcome, _ = doc["outcome"].(string)
			}
		}
		if raw, err := os.ReadFile(filepath.Join(runDir, "log.jsonl")); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				if line == "" {
					continue
				}
				var ev map[string]any
				if json.Unmarshal([]byte(line), &ev) != nil || ev["event"] != "goal_pass" {
					continue
				}
				gp := goalPass{}
				if p, ok := ev["pass"].(float64); ok {
					gp.Pass = int(p)
				}
				if list, ok := ev["unmet"].([]any); ok {
					for _, item := range list {
						if str, ok := item.(string); ok {
							gp.Unmet = append(gp.Unmet, str)
						}
					}
				}
				res.GoalPasses = append(res.GoalPasses, gp)
			}
		}
	}

	for _, rel := range spec.Inspect {
		if raw, err := os.ReadFile(filepath.Join(root, rel)); err == nil {
			res.WorktreeFiles[rel] = string(raw)
		}
		if out, err := runGit(root, gitEnv, "show", "HEAD:"+rel); err == nil {
			res.CommittedFiles[rel] = out
		}
	}
	return res, nil
}

func main() {
	var spec driverSpec
	if err := json.NewDecoder(os.Stdin).Decode(&spec); err != nil {
		fmt.Fprintf(os.Stderr, "decode spec: %v\n", err)
		os.Exit(2)
	}
	res, err := runDriver(context.Background(), spec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "driver error: %v\n", err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(res); err != nil {
		fmt.Fprintf(os.Stderr, "encode result: %v\n", err)
		os.Exit(1)
	}
}
