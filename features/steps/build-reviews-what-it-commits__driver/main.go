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
	"strings"
	"sync"
	"time"

	"github.com/KogenAI/kogen-build/build"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

const testSlug = "sample-intent"

const sampleFeature = "Feature: Sample\n  Scenario: Greets the reviewer\n    Given a baseline\n    Then it greets\n"

const unmetFinding = "unmet scenario: Greets the reviewer"

type report struct {
	Exit              int      `json:"exit"`
	Error             string   `json:"error"`
	Output            string   `json:"output"`
	FirstExit         int      `json:"first_exit"`
	FirstError        string   `json:"first_error"`
	HeadChanged       bool     `json:"head_changed"`
	CommittedApp      string   `json:"committed_app"`
	CommittedFiles    []string `json:"committed_files"`
	ReviewRequests    []string `json:"review_requests"`
	LastVerdict       string   `json:"last_verdict"`
	LastFindings      string   `json:"last_findings"`
	ApprovedVsCommit  []string `json:"approved_vs_commit"`
	IntentFilesOnDisk bool     `json:"intent_files_on_disk"`
}

type call struct {
	name string
	args map[string]any
}

func main() {
	rep, err := runScenario(os.Args[1])
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(rep)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runScenario(mode string) (report, error) {
	rep := report{}
	base, err := os.MkdirTemp("", "kogen-review-commits-*")
	if err != nil {
		return rep, err
	}
	defer os.RemoveAll(base)
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return rep, err
	}
	root, home, aux := filepath.Join(base, "repo"), filepath.Join(base, "home"), filepath.Join(base, "aux")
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

	expected, err := project.ParseGherkin(sampleFeature)
	if err != nil {
		return rep, err
	}
	green, err := writeCucumberReport(aux, "green.ndjson", project.FeaturePath(testSlug), expected, "")
	if err != nil {
		return rep, err
	}
	red, err := writeCucumberReport(aux, "red.ndjson", project.FeaturePath(testSlug), expected, "FAILED")
	if err != nil {
		return rep, err
	}
	accept := filepath.Join(aux, "accept.sh")
	writeFile(accept, fmt.Sprintf("#!/bin/sh\nif grep -q candidate app.txt; then cp '%s' \"$KOGEN_ACCEPTANCE_REPORT\"; exit 0; fi\ncp '%s' \"$KOGEN_ACCEPTANCE_REPORT\"\nexit 1\n", green, red), 0o755)
	cfg := &project.Config{Acceptance: &project.Acceptance{Run: accept, StepsDir: "features/steps"}}
	writeFile(filepath.Join(root, ".kogen/project.yaml"), project.RenderConfig(cfg), 0o644)
	writeFile(filepath.Join(root, "README.md"), "# Sample\n", 0o644)
	writeFile(filepath.Join(root, "app.txt"), "baseline\n", 0o644)
	writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n", 0o644)
	writeFile(filepath.Join(root, ".kogen/intents/other/draft.md"), "other intent\n", 0o644)
	mustGit("add", "-A")
	mustGit("commit", "-qm", "baseline")

	writeFile(filepath.Join(root, project.IntentMDPath(testSlug)), "# Update sample app\n\nSlug: sample-intent\nModel: not applicable — sample driver fixture\n\nAcceptance:\n- .kogen/intents/sample-intent/acceptance.feature\n- features/steps/sample_steps.js\n\n## Tests\n- sample behavior: acceptance scenario (existing)\n\n## Source comparison\n- addressed: update sample app; source request; contract Tests.\n\n## Feasibility\n- none\n", 0o644)
	writeFile(filepath.Join(root, project.FeaturePath(testSlug)), sampleFeature, 0o644)
	writeFile(filepath.Join(root, "features/steps/sample_steps.js"), "// sample steps\n", 0o644)

	loaded, err := project.LoadConfig(root)
	if err != nil {
		return rep, err
	}
	baseline, err := project.Baseline(root, testSlug, loaded)
	if err != nil {
		return rep, err
	}
	start := mustGit("rev-parse", "HEAD")
	if err := project.WriteApproval(root, project.Approval{
		Slug: testSlug, SHA256: project.Hash(root, baseline), Base: start,
		Approver: "Kogen Driver <driver@example.invalid>", ApprovedAt: "2026-10-22T00:00:00Z",
	}); err != nil {
		return rep, err
	}
	cred, err := json.Marshal(map[string]any{
		"client_id": "oaiapp_fake", "access_token": "fake-access-token", "refresh_token": "fake-refresh-token",
		"expires_at": time.Now().Unix() + 86400, "scope": "openid", "email": "driver@example.invalid",
	})
	if err != nil {
		return rep, err
	}
	writeFile(filepath.Join(home, ".kogen/credentials/chatgpt.json"), string(cred), 0o600)

	builder := []call{{"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}}}
	if mode == "other-intent" {
		builder = append([]call{{"shell", map[string]any{"command": "echo added > .kogen/intents/other/added.md"}}}, builder...)
	}
	approve := call{"submit_review", map[string]any{"verdict": "approve", "findings": []any{}}}
	changes := func(message string) call {
		return call{"submit_review", map[string]any{"verdict": "changes", "cannot_repair": message, "findings": []any{
			map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": message},
		}}}
	}
	var reviewer []call
	switch mode {
	case "repair":
		reviewer = []call{{"write_file", map[string]any{"path": "app.txt", "content": "candidate\nrepaired\n"}}}
	case "unmet":
		reviewer = []call{changes(unmetFinding)}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopAtReview := mode == "resume"
	var mu sync.Mutex
	ids := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		ids++
		var next *call
		if strings.Contains(string(body), `"name":"submit_review"`) {
			rep.ReviewRequests = append(rep.ReviewRequests, string(body))
			if stopAtReview {
				stopAtReview = false
				cancel()
				return
			}
			if len(reviewer) > 0 {
				next, reviewer = &reviewer[0], reviewer[1:]
			} else if mode == "unmet" {
				c := changes(unmetFinding)
				next = &c
			} else {
				next = &approve
			}
		} else if len(builder) > 0 {
			next, builder = &builder[0], builder[1:]
		}
		item := map[string]any{"type": "message", "id": fmt.Sprintf("msg-%d", ids), "role": "assistant", "status": "completed",
			"content": []any{map[string]any{"type": "output_text", "text": "done"}}}
		if next != nil {
			args, err := json.Marshal(next.args)
			if err != nil {
				return
			}
			item = map[string]any{"type": "function_call", "id": fmt.Sprintf("function-%d", ids), "call_id": fmt.Sprintf("call-%d", ids),
				"name": next.name, "arguments": string(args)}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "req-driver")
		for _, event := range []map[string]any{
			{"type": "response.output_item.done", "output_index": 0, "item": item},
			{"type": "response.completed", "response": map[string]any{"usage": map[string]any{
				"input_tokens": 1, "input_tokens_details": map[string]any{"cached_tokens": 0},
				"output_tokens": 1, "output_tokens_details": map[string]any{"reasoning_tokens": 0}}}},
		} {
			data, err := json.Marshal(event)
			if err != nil {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
	}))
	defer srv.Close()

	runEnv := isolatedEnv("HOME="+home, "KOGEN_PROVIDER_URL="+srv.URL, "KOGEN_AUTH_URL="+srv.URL)
	deps := build.Deps{Client: &provider.Client{Cache: provider.NewCache(nil), Version: "kogen dev+driver"}, Tools: verify.Tools{}}
	var out strings.Builder
	session := func() *sys.Session {
		s := sys.NewWith(runEnv, root)
		s.Stdout, s.Stderr = &out, &out
		return s
	}
	runsDir := filepath.Join(root, ".kogen/local/runs")
	runID := func() (string, error) {
		entries, err := os.ReadDir(runsDir)
		if err != nil {
			return "", err
		}
		for _, e := range entries {
			if e.IsDir() {
				return e.Name(), nil
			}
		}
		return "", fmt.Errorf("no run under %s: %s", runsDir, out.String())
	}
	exit, err := build.Build(ctx, session(), build.Input{Deps: deps, Project: root, Slug: testSlug})
	if mode == "resume" {
		rep.FirstExit = exit
		if err != nil {
			rep.FirstError = err.Error()
		}
		id, idErr := runID()
		if idErr != nil {
			return rep, idErr
		}
		exit, err = build.Resume(context.Background(), session(), build.ResumeInput{Deps: deps, Project: root, ID: id})
	}
	rep.Exit, rep.Output = exit, out.String()
	if err != nil {
		rep.Error = err.Error()
	}

	rep.HeadChanged = mustGit("rev-parse", "HEAD") != start
	rep.CommittedFiles = strings.Split(mustGit("ls-tree", "-r", "--name-only", "HEAD"), "\n")
	rep.CommittedApp = mustGit("show", "HEAD:app.txt")
	_, intentErr := os.Stat(filepath.Join(root, project.IntentMDPath(testSlug)))
	_, featureErr := os.Stat(filepath.Join(root, project.FeaturePath(testSlug)))
	rep.IntentFilesOnDisk = intentErr == nil && featureErr == nil

	records, err := filepath.Glob(filepath.Join(runsDir, "*", "review-*.json"))
	if err != nil {
		return rep, err
	}
	for _, name := range records {
		raw, err := os.ReadFile(name)
		if err != nil {
			return rep, err
		}
		var record struct {
			Verdict  string          `json:"verdict"`
			Tree     string          `json:"tree"`
			Findings json.RawMessage `json:"findings"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return rep, err
		}
		rep.LastVerdict, rep.LastFindings = record.Verdict, string(record.Findings)
		if record.Verdict == "approve" && rep.HeadChanged {
			rep.ApprovedVsCommit = strings.Fields(mustGit("diff", "--name-only", record.Tree, "HEAD"))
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
