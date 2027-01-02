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

const (
	slug     = "sample-change"
	sentence = "This change retires all earlier Intent folders."
)

const cucumberRun = `NODE_PATH="$KOGEN_CUCUMBER" "$KOGEN_NODE" "$KOGEN_CUCUMBER/@cucumber/cucumber/bin/cucumber.js" --strict --require 'features/steps/*.js' --format "message:$KOGEN_ACCEPTANCE_REPORT" "$KOGEN_ACCEPTANCE_FEATURES"`

var earlierSlugs = []string{"old-one", "old-two", "old-three"}

type call struct {
	name string
	args map[string]any
}

type report struct {
	Exit          int      `json:"exit"`
	Output        string   `json:"output"`
	Landed        bool     `json:"landed"`
	Files         []string `json:"files"`
	BuilderInputs string   `json:"builderInputs"`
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

func shell(command string) call { return call{"shell", map[string]any{"command": command}} }

func actionCall(action string) call {
	switch action {
	case "deletes the 3 earlier Intent folders":
		return shell("rm -r .kogen/intents/old-one .kogen/intents/old-two .kogen/intents/old-three")
	case "edits 1 file in an earlier Intent folder":
		return shell("printf 'edited\\n' > .kogen/intents/old-one/intent.md")
	case "deletes 1 step file of an earlier Intent":
		return shell("rm features/steps/old-one__steps.js")
	case "deletes 1 file in an earlier Intent folder":
		return shell("rm .kogen/intents/old-one/intent.md")
	case "ends the 1 feature file that used an old step file":
		return shell("rm spec/features/old.feature")
	case "edits a step file named after a removed Intent":
		return shell("printf '\\n' >> features/steps/old-one__steps.js")
	}
	panic("unknown action " + action)
}

func written(form string) string {
	switch form {
	case "has":
		return sentence
	case "fences":
		return "```\n" + sentence + "\n```"
	case "backticks":
		return "`" + sentence + "`"
	case "lacks":
		return ""
	}
	panic("unknown form " + form)
}

func run(repository, form, action string) report {
	tmp, err := os.MkdirTemp("", "kogen-retiring-folders-")
	must(err)
	defer os.RemoveAll(tmp)
	root, home := filepath.Join(tmp, "repo"), filepath.Join(tmp, "home")
	must(os.MkdirAll(root, 0o755))
	git(root, "init", "-q", "--initial-branch=main")
	git(root, "config", "user.name", "Driver")
	git(root, "config", "user.email", "driver@example.invalid")
	git(root, "config", "commit.gpgsign", "false")
	cfg := &project.Config{
		Checks:     []project.Check{{Name: "quick", Run: "true"}},
		Acceptance: &project.Acceptance{Run: cucumberRun, StepsDir: "features/steps"},
	}
	write(root, ".kogen/project.yaml", project.RenderConfig(cfg))
	write(root, ".gitignore", ".kogen/local/\n")
	for _, earlier := range earlierSlugs {
		write(root, project.IntentMDPath(earlier), "# "+earlier+"\n")
		write(root, project.FeaturePath(earlier), "Feature: "+earlier+"\n")
		write(root, "features/steps/"+earlier+"__steps.js", "const { Then } = require('@cucumber/cucumber');\nThen('"+earlier+" holds', () => {});\n")
	}
	write(root, "spec/features/old.feature", "Feature: Old\n  Scenario: Old one\n    Then old-one holds\n")
	git(root, "add", "-A")
	git(root, "commit", "-qm", "baseline")
	if repository == "folders-removed" {
		git(root, "rm", "-qr", ".kogen/intents")
		git(root, "commit", "-qm", "remove earlier Intent folders")
	}
	start := git(root, "rev-parse", "HEAD")

	write(root, project.IntentMDPath(slug), "# Change the sample\n\nSlug: "+slug+"\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nChange the sample.\n\n"+written(form)+"\n")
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

	builder := []call{
		actionCall(action),
		{"write_file", map[string]any{"path": project.FeaturePath(slug), "content": "# no observable change: removes old material\n"}},
		{"finish", map[string]any{"summary": "done"}},
	}
	rep := report{}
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
		if failure, ok := sys.AsError(err); ok {
			rep.Output += " " + failure.Class + "/" + failure.Reason
		}
	}
	rep.Landed = git(root, "rev-parse", "HEAD") != start
	rep.Files = strings.Split(git(root, "ls-tree", "-r", "--name-only", "HEAD"), "\n")
	return rep
}

func main() {
	must(json.NewEncoder(os.Stdout).Encode(run(os.Args[1], os.Args[2], os.Args[3])))
}
