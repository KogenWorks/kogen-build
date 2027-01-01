package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/KogenAI/kogen-build/build"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

const testSlug = "sample-intent"

const sampleFeature = "Feature: Sample\n  Scenario: Works\n    Given a baseline\n    Then it works\n"

type report struct {
	Mode          string   `json:"mode"`
	ExitCode      int      `json:"exit_code"`
	Error         string   `json:"error,omitempty"`
	StartHead     string   `json:"start_head"`
	EndHead       string   `json:"end_head"`
	HeadChanged   bool     `json:"head_changed"`
	Outcome       string   `json:"outcome"`
	Passes        int      `json:"passes"`
	Reviews       int      `json:"reviews"`
	ReviewVerdict string   `json:"review_verdict"`
	AppContent    string   `json:"app_content"`
	HeadFiles     []string `json:"head_files"`
	OwnOnDisk     bool     `json:"own_on_disk"`
	OtherOnDisk   bool     `json:"other_on_disk"`
	ResumeExit    int      `json:"resume_exit"`
	ResumeError   string   `json:"resume_error,omitempty"`
	ResumeOutput  string   `json:"resume_output,omitempty"`
	BuildOutput   string   `json:"build_output,omitempty"`
	BuildStderr   string   `json:"build_stderr,omitempty"`
}

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "product" && os.Args[1] != "intent-only") {
		fmt.Fprintf(os.Stderr, "usage: %s <product|intent-only>\n", os.Args[0])
		os.Exit(2)
	}
	rep, err := runScenario(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

func runScenario(mode string) (report, error) {
	rep := report{Mode: mode}
	base, err := os.MkdirTemp("", "kogen-stop-intent-*")
	if err != nil {
		return rep, err
	}
	defer os.RemoveAll(base)
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return rep, err
	}
	root := filepath.Join(base, "repo")
	home := filepath.Join(base, "home")
	aux := filepath.Join(base, "aux")
	for _, d := range []string{root, home, aux} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return rep, err
		}
	}

	gitEnv := isolatedEnv("HOME=" + home)
	mustGit := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = gitEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			panic(fmt.Sprintf("git %s: %v\n%s", strings.Join(args, " "), err, out))
		}
		return strings.TrimSpace(string(out))
	}
	mustGit("init", "-q", "-b", "main")
	mustGit("config", "user.name", "Kogen Driver")
	mustGit("config", "user.email", "driver@example.invalid")
	mustGit("config", "commit.gpgsign", "false")

	writeFile(filepath.Join(root, "README.md"), "# Sample\n", 0o644)
	writeFile(filepath.Join(root, "app.txt"), "baseline\n", 0o644)
	writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n", 0o644)

	expected, err := project.ParseGherkin(sampleFeature)
	if err != nil {
		return rep, err
	}
	greenReport, err := writeCucumberReport(aux, "green.ndjson", project.FeaturePath(testSlug), expected, "")
	if err != nil {
		return rep, err
	}
	redReport, err := writeCucumberReport(aux, "red.ndjson", project.FeaturePath(testSlug), expected, "FAILED")
	if err != nil {
		return rep, err
	}

	accept := filepath.Join(aux, "accept.sh")
	acceptBody := fmt.Sprintf("#!/bin/sh\nif grep -qx candidate app.txt; then cp '%s' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 0; fi\ncp '%s' \"$KOGEN_ACCEPTANCE_REPORT\"\nexit 1\n", greenReport, redReport)
	if mode == "intent-only" {
		acceptBody = fmt.Sprintf("#!/bin/sh\nif test -f app.txt; then cp '%s' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 0; fi\ncp '%s' \"$KOGEN_ACCEPTANCE_REPORT\"\nexit 1\n", greenReport, redReport)
	}
	writeFile(accept, acceptBody, 0o755)
	cfg := &project.Config{Acceptance: &project.Acceptance{Run: accept, StepsDir: "features/steps"}}
	writeFile(filepath.Join(root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
	if mode == "intent-only" {
		writeFile(filepath.Join(root, "features/steps/sample_steps.js"), "// sample steps\n", 0o644)
		mustGit("add", "README.md", "app.txt", ".gitignore", ".kogen/project.yaml", "features/steps/sample_steps.js")
	} else {
		mustGit("add", "README.md", "app.txt", ".gitignore", ".kogen/project.yaml")
	}
	mustGit("commit", "-qm", "baseline")

	intentMD := `# Update sample app

Slug: sample-intent
Model: not applicable — sample driver fixture

Acceptance:
- .kogen/intents/sample-intent/acceptance.feature
- features/steps/sample_steps.js

## Tests
- sample behavior: acceptance scenario (existing)

## Source comparison
- addressed: update sample app; source request; contract Tests.

## Feasibility
- none
`
	writeFile(filepath.Join(root, project.IntentMDPath(testSlug)), intentMD, 0o644)
	writeFile(filepath.Join(root, project.FeaturePath(testSlug)), sampleFeature, 0o644)
	if mode != "intent-only" {
		writeFile(filepath.Join(root, "features/steps/sample_steps.js"), "// sample steps\n", 0o644)
	}

	if mode == "product" {
		writeFile(filepath.Join(root, ".kogen/intents/other/draft.md"), "other intent\n", 0o644)
		mustGit("add", ".kogen/intents/other/draft.md")
	}

	loadedCfg, err := project.LoadConfig(root)
	if err != nil {
		return rep, err
	}
	baseline, err := project.Baseline(root, testSlug, loadedCfg)
	if err != nil {
		return rep, err
	}
	start := mustGit("rev-parse", "HEAD")
	rep.StartHead = start
	if err := project.WriteApproval(root, project.Approval{
		Slug:       testSlug,
		SHA256:     project.Hash(root, baseline),
		Base:       start,
		Approver:   "Kogen Driver <driver@example.invalid>",
		ApprovedAt: "2026-10-22T00:00:00Z",
	}); err != nil {
		return rep, err
	}

	credDir := filepath.Join(home, ".kogen", "credentials")
	if err := os.MkdirAll(credDir, 0o700); err != nil {
		return rep, err
	}
	cred, _ := json.Marshal(map[string]any{
		"client_id": "oaiapp_fake", "access_token": "fake-access-token", "refresh_token": "fake-refresh-token",
		"expires_at": time.Now().Unix() + 86400, "scope": "openid", "email": "driver@example.invalid",
	})
	writeFile(filepath.Join(credDir, "chatgpt.json"), string(cred), 0o600)

	var mu sync.Mutex
	var ids atomic.Int64
	wroteApp := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		body := string(bodyBytes)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "req-driver")
		var items []map[string]any
		if strings.Contains(body, `"name":"submit_review"`) {
			args, _ := json.Marshal(map[string]any{"verdict": "approve", "findings": []any{}})
			id := ids.Add(1)
			items = append(items, map[string]any{
				"type": "function_call", "id": fmt.Sprintf("function-%d", id), "call_id": fmt.Sprintf("call-%d", id),
				"name": "submit_review", "arguments": string(args),
			})
		} else if mode == "product" {
			mu.Lock()
			if !wroteApp {
				wroteApp = true
				args, _ := json.Marshal(map[string]any{"path": "app.txt", "content": "candidate\n"})
				id := ids.Add(1)
				items = append(items, map[string]any{
					"type": "function_call", "id": fmt.Sprintf("function-%d", id), "call_id": fmt.Sprintf("call-%d", id),
					"name": "write_file", "arguments": string(args),
				})
			}
			mu.Unlock()
		}
		if len(items) == 0 {
			id := ids.Add(1)
			items = append(items, map[string]any{
				"type":    "message",
				"id":      fmt.Sprintf("msg-%d", id),
				"role":    "assistant",
				"status":  "completed",
				"content": []any{map[string]any{"type": "output_text", "text": "done"}},
			})
		}
		for i, it := range items {
			b, _ := json.Marshal(map[string]any{"type": "response.output_item.done", "output_index": i, "item": it})
			_, _ = io.WriteString(w, "data: "+string(b)+"\n\n")
		}
		done, _ := json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"usage": map[string]any{
			"input_tokens": 1, "input_tokens_details": map[string]any{"cached_tokens": 0},
			"output_tokens": 1, "output_tokens_details": map[string]any{"reasoning_tokens": 0}}}})
		_, _ = io.WriteString(w, "data: "+string(done)+"\n\n")
	}))
	defer srv.Close()

	runEnv := isolatedEnv("HOME="+home, "KOGEN_PROVIDER_URL="+srv.URL, "KOGEN_AUTH_URL="+srv.URL)
	s := sys.NewWith(runEnv, root)
	var out, errs strings.Builder
	s.Stdout, s.Stderr = &out, &errs
	deps := build.Deps{
		Client: &provider.Client{Cache: provider.NewCache(nil), Version: "kogen dev+driver"},
		Tools:  verify.Tools{},
	}
	exit, err := build.Build(context.Background(), s, build.Input{Deps: deps, Project: root, Slug: testSlug})
	rep.ExitCode = exit
	rep.BuildOutput = out.String()
	rep.BuildStderr = errs.String()
	if err != nil {
		rep.Error = err.Error()
	}

	rep.EndHead = mustGit("rev-parse", "HEAD")
	rep.HeadChanged = rep.EndHead != rep.StartHead
	filesRaw := mustGit("ls-tree", "-r", "--name-only", "HEAD")
	if filesRaw != "" {
		rep.HeadFiles = strings.Split(filesRaw, "\n")
	}
	slices.Sort(rep.HeadFiles)
	if data, err := os.ReadFile(filepath.Join(root, "app.txt")); err == nil {
		rep.AppContent = string(data)
	}
	_, err1 := os.Stat(filepath.Join(root, project.IntentMDPath(testSlug)))
	_, err2 := os.Stat(filepath.Join(root, project.FeaturePath(testSlug)))
	rep.OwnOnDisk = err1 == nil && err2 == nil
	if mode == "product" {
		_, err3 := os.Stat(filepath.Join(root, ".kogen/intents/other/draft.md"))
		rep.OtherOnDisk = err3 == nil
	}

	runsDir := filepath.Join(root, ".kogen/local/runs")
	entries, _ := os.ReadDir(runsDir)
	var runID string
	for _, e := range entries {
		if e.IsDir() {
			runID = e.Name()
		}
	}
	if runID != "" {
		if raw, err := os.ReadFile(filepath.Join(runsDir, runID, "result.json")); err == nil {
			var res map[string]any
			if json.Unmarshal(raw, &res) == nil {
				if v, ok := res["outcome"].(string); ok {
					rep.Outcome = v
				}
				if v, ok := res["passes"].(float64); ok {
					rep.Passes = int(v)
				}
				if v, ok := res["reviews"].(float64); ok {
					rep.Reviews = int(v)
				}
			}
		}
		if raw, err := os.ReadFile(filepath.Join(runsDir, runID, "review-1.json")); err == nil {
			var rev map[string]any
			if json.Unmarshal(raw, &rev) == nil {
				if v, ok := rev["verdict"].(string); ok {
					rep.ReviewVerdict = v
				}
			}
		}
		if mode == "product" && exit == 0 {
			var rOut, rErr strings.Builder
			rs := sys.NewWith(runEnv, root)
			rs.Stdout, rs.Stderr = &rOut, &rErr
			rExit, rErrVal := build.Resume(context.Background(), rs, build.ResumeInput{Deps: deps, Project: root, ID: runID})
			rep.ResumeExit = rExit
			rep.ResumeOutput = rOut.String()
			if rErrVal != nil {
				rep.ResumeError = rErrVal.Error()
			}
		}
	}
	return rep, nil
}

func writeCucumberReport(dir, name, uri string, expected []project.Scenario, status string) (string, error) {
	type obj = map[string]any
	var children, events []any
	for i, s := range expected {
		var steps []any
		for j, st := range s.Steps {
			steps = append(steps, obj{"id": fmt.Sprintf("ast-step-%d-%d", i, j), "location": obj{"line": st.Line}, "keyword": st.Keyword})
		}
		children = append(children, obj{"scenario": obj{"id": fmt.Sprintf("ast-scenario-%d", i), "location": obj{"line": s.Line}, "steps": steps, "examples": []any{}}})
	}
	events = append(events, obj{"gherkinDocument": obj{"uri": uri, "feature": obj{"children": children}}})
	for i, s := range expected {
		pickle, tcase, started := fmt.Sprintf("pickle-%d", i), fmt.Sprintf("case-%d", i), fmt.Sprintf("started-%d", i)
		var pickleSteps, testSteps, finished []any
		for j, st := range s.Steps {
			pid, tid := fmt.Sprintf("pickle-step-%d-%d", i, j), fmt.Sprintf("test-step-%d-%d", i, j)
			pickleSteps = append(pickleSteps, obj{"id": pid, "astNodeIds": []any{fmt.Sprintf("ast-step-%d-%d", i, j)}, "text": st.Text})
			testSteps = append(testSteps, obj{"id": tid, "pickleStepId": pid})
			result := obj{"status": "PASSED"}
			if status != "" {
				result = obj{"status": status}
				if status == "FAILED" {
					result["message"] = "boom: the candidate is red"
				}
			}
			finished = append(finished, obj{"testStepFinished": obj{"testCaseStartedId": started, "testStepId": tid, "testStepResult": result}})
		}
		events = append(events,
			obj{"pickle": obj{"id": pickle, "uri": uri, "name": s.Name, "astNodeIds": []any{fmt.Sprintf("ast-scenario-%d", i)}, "steps": pickleSteps}},
			obj{"testCase": obj{"id": tcase, "pickleId": pickle, "testSteps": testSteps}},
			obj{"testCaseStarted": obj{"id": started, "testCaseId": tcase}})
		events = append(events, finished...)
		events = append(events, obj{"testCaseFinished": obj{"testCaseStartedId": started, "willBeRetried": false}})
	}
	var lines []string
	for _, e := range events {
		b, err := json.Marshal(e)
		if err != nil {
			return "", err
		}
		lines = append(lines, string(b))
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return "", err
	}
	return path, nil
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

func writeFile(path, content string, mode os.FileMode) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		panic(err)
	}
}
