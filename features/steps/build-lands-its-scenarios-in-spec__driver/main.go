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

const slug = "sample-change"

const cucumberRun = `NODE_PATH="$KOGEN_CUCUMBER" "$KOGEN_NODE" "$KOGEN_CUCUMBER/@cucumber/cucumber/bin/cucumber.js" --strict --require 'features/steps/*.js' --format "message:$KOGEN_ACCEPTANCE_REPORT" "$KOGEN_ACCEPTANCE_FEATURES"`

const projectCheck = `#!/bin/sh
[ -d spec/features ] || exit 0
NODE_PATH="$KOGEN_CUCUMBER" "$KOGEN_NODE" "$KOGEN_CUCUMBER/@cucumber/cucumber/bin/cucumber.js" --strict --require 'features/steps/*.js' spec/features
`

func greeting(word string) string {
	return "Feature: Greeting\n  Scenario: The app greets\n    Then the app says \"" + word + "\"\n"
}

const greetingSteps = `const assert = require('node:assert/strict');
const fs = require('node:fs');
const { Then } = require('@cucumber/cucumber');
Then('the app says {string}', (word) => assert.equal(fs.readFileSync('app.txt', 'utf8').trim(), word));
`

type call struct {
	name string
	args map[string]any
}

type report struct {
	Exit          int      `json:"exit"`
	Output        string   `json:"output"`
	Landed        bool     `json:"landed"`
	Files         []string `json:"files"`
	SpecBefore    bool     `json:"specBefore"`
	Scenarios     []string `json:"scenarios"`
	CloneCheck    string   `json:"cloneCheck"`
	CloneExit     int      `json:"cloneExit"`
	BuilderInputs string   `json:"builderInputs"`
	Result        string   `json:"result"`
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func write(root, path, content string) {
	full := filepath.Join(root, path)
	must(os.MkdirAll(filepath.Dir(full), 0o755))
	must(os.WriteFile(full, []byte(content), 0o644))
}

func git(root string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %s", args, out))
	}
	return strings.TrimSpace(string(out))
}

func writeFile(path, content string) call {
	return call{"write_file", map[string]any{"path": path, "content": content}}
}

var finish = call{"finish", map[string]any{"summary": "done"}}

func script(mode string) []call {
	acceptance := "# model: none — stateless\n" + greeting("hello")
	switch mode {
	case "adds":
		return []call{writeFile("app.txt", "hello\n"), writeFile(project.FeaturePath(slug), acceptance),
			writeFile("features/steps/greeting_steps.js", greetingSteps), finish,
			writeFile("spec/features/greeting.feature", greeting("hello")), finish}
	case "changes":
		return []call{writeFile("app.txt", "welcome\n"), writeFile(project.FeaturePath(slug), "# model: none — stateless\n"+greeting("welcome")),
			writeFile("spec/features/greeting.feature", greeting("welcome")), finish}
	case "orphan":
		return []call{writeFile("app.txt", "hello\n"), writeFile(project.FeaturePath(slug), acceptance),
			writeFile("features/steps/greeting_steps.js", greetingSteps),
			writeFile("features/steps/orphan_steps.js", "const { Then } = require('@cucumber/cucumber');\nThen('nothing promises this', () => {});\n"),
			writeFile("spec/features/greeting.feature", greeting("hello")), finish}
	case "ends":
		return []call{writeFile("app.txt", "plain\n"), writeFile(project.FeaturePath(slug), "# model: none — stateless\n"+greeting("plain")),
			writeFile("spec/features/greeting.feature", "Feature: Greeting\n  Scenario: The app is plain\n    Then the file holds plain text\n"),
			writeFile("features/steps/plain_steps.js", "const { Then } = require('@cucumber/cucumber');\nThen('the file holds plain text', () => {});\n"), finish}
	case "unobservable":
		return []call{writeFile("pin.txt", "2\n"), writeFile(project.FeaturePath(slug), "# no observable change: moved the version pin\n"), finish}
	}
	panic("unknown mode " + mode)
}

func run(mode string) report {
	tmp, err := os.MkdirTemp("", "kogen-lands-spec-")
	must(err)
	defer os.RemoveAll(tmp)
	root, home := filepath.Join(tmp, "repo"), filepath.Join(tmp, "home")
	must(os.MkdirAll(root, 0o755))
	git(root, "init", "-q", "--initial-branch=main")
	git(root, "config", "user.name", "Driver")
	git(root, "config", "user.email", "driver@example.invalid")
	git(root, "config", "commit.gpgsign", "false")
	cfg := &project.Config{
		Checks:     []project.Check{{Name: "spec", Run: "sh check.sh"}},
		Acceptance: &project.Acceptance{Run: cucumberRun, StepsDir: "features/steps"},
	}
	write(root, ".kogen/project.yaml", project.RenderConfig(cfg))
	write(root, "check.sh", projectCheck)
	write(root, "app.txt", "nothing\n")
	write(root, "pin.txt", "1\n")
	write(root, ".gitignore", ".kogen/local/\n")
	if mode == "changes" || mode == "ends" {
		write(root, "app.txt", "hello\n")
		write(root, "spec/features/greeting.feature", greeting("hello"))
		write(root, "features/steps/greeting_steps.js", greetingSteps)
	}
	git(root, "add", "-A")
	git(root, "commit", "-qm", "baseline")
	start := git(root, "rev-parse", "HEAD")
	rep := report{}
	_, statErr := os.Stat(filepath.Join(root, "spec"))
	rep.SpecBefore = statErr == nil

	write(root, project.IntentMDPath(slug), "# Change the sample\n\nSlug: "+slug+"\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nChange the sample.\n")
	loaded, err := project.LoadConfig(root)
	must(err)
	baseline, err := project.Baseline(root, slug, loaded)
	must(err)
	must(project.WriteApproval(root, project.Approval{Slug: slug, SHA256: project.Hash(root, baseline), Base: start,
		Approver: "Driver <driver@example.invalid>", ApprovedAt: "2027-01-02T00:00:00Z"}))
	cred, err := json.Marshal(map[string]any{"client_id": "oaiapp_fake", "access_token": "fake", "refresh_token": "fake",
		"expires_at": time.Now().Unix() + 86400, "scope": "openid", "email": "driver@example.invalid"})
	must(err)
	write(home, ".kogen/credentials/chatgpt.json", string(cred))

	builder := script(mode)
	var mu sync.Mutex
	ids := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		must(err)
		mu.Lock()
		defer mu.Unlock()
		ids++
		var next *call
		if strings.Contains(string(body), `"name":"submit_review"`) {
			next = &call{"submit_review", map[string]any{"verdict": "approve", "findings": []any{}}}
		} else {
			rep.BuilderInputs = string(body)
			if len(builder) == 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			next, builder = &builder[0], builder[1:]
		}
		args, err := json.Marshal(next.args)
		must(err)
		item, err := json.Marshal(map[string]any{"type": "response.output_item.done", "output_index": 0, "item": map[string]any{
			"type": "function_call", "id": fmt.Sprintf("fn-%d", ids), "call_id": fmt.Sprintf("call-%d", ids), "name": next.name, "arguments": string(args)}})
		must(err)
		done, err := json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"usage": map[string]any{
			"input_tokens": 1, "input_tokens_details": map[string]any{"cached_tokens": 0},
			"output_tokens": 1, "output_tokens_details": map[string]any{"reasoning_tokens": 0}}}})
		must(err)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: %s\n\n", item, done)
	}))
	defer server.Close()

	env := append(os.Environ(), "HOME="+home, "KOGEN_PROVIDER_URL="+server.URL, "KOGEN_AUTH_URL="+server.URL)
	s := sys.NewWith(env, root)
	var out, errs strings.Builder
	s.Stdout, s.Stderr = &out, &errs
	tools := verify.Tools{Node: os.Getenv("KOGEN_NODE"), Cucumber: os.Getenv("KOGEN_CUCUMBER")}
	rep.Exit, err = build.Build(context.Background(), s, build.Input{Project: root, Slug: slug, Deps: build.Deps{
		Client: &provider.Client{Cache: provider.NewCache(nil), Version: "kogen dev+driver"}, Tools: tools}})
	rep.Output = out.String() + errs.String()
	if err != nil {
		rep.Output += err.Error()
	}
	rep.Landed = git(root, "rev-parse", "HEAD") != start
	rep.Files = strings.Split(git(root, "ls-tree", "-r", "--name-only", "HEAD"), "\n")
	results, err := filepath.Glob(filepath.Join(root, ".kogen/local/runs/*/result.json"))
	must(err)
	for _, p := range results {
		data, err := os.ReadFile(p)
		must(err)
		rep.Result = string(data)
	}
	clone := filepath.Join(tmp, "clone")
	git(tmp, "clone", "-q", root, clone)
	for _, file := range rep.Files {
		if strings.HasPrefix(file, "spec/") && strings.HasSuffix(file, ".feature") {
			data, err := os.ReadFile(filepath.Join(clone, file))
			must(err)
			for _, line := range strings.Split(string(data), "\n") {
				if name, ok := strings.CutPrefix(strings.TrimSpace(line), "Scenario: "); ok {
					rep.Scenarios = append(rep.Scenarios, name)
				}
			}
		}
	}
	check := exec.Command("sh", "check.sh")
	check.Dir = clone
	output, err := check.CombinedOutput()
	rep.CloneCheck = string(output)
	if err != nil {
		rep.CloneExit = 1
	}
	return rep
}

func main() {
	must(json.NewEncoder(os.Stdout).Encode(run(os.Args[1])))
}
