package build

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-review/review"
)

type recordingReviewer struct {
	mu     sync.Mutex
	inputs []review.Input
}

func (r *recordingReviewer) Review(ctx context.Context, in review.Input, env review.Env) (review.Result, error) {
	r.mu.Lock()
	r.inputs = append(r.inputs, in)
	r.mu.Unlock()
	rec := ReviewRecord{N: in.Number, Verdict: "approve", Tree: in.Candidate.Tree, Findings: []map[string]any{}}
	if err := env.Reviewed(rec); err != nil {
		return review.Result{}, err
	}
	return review.Result{Pass: in.Evidence.Pass, Record: rec}, nil
}

func (r *recordingReviewer) Resume(ctx context.Context, in review.Input, env review.Env) (review.Result, error) {
	return r.Review(ctx, in, env)
}

func (r *recordingReviewer) seen() []review.Input {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]review.Input(nil), r.inputs...)
}

func studioRulesForbiddenEnv(t *testing.T, external bool) (*env, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t)
	e.extraEnv = append(e.extraEnv, "STUDIO_RULES_TOKEN=synthetic-token")
	e.write(".kogen/studio-rules.yaml", "version: 1\nurl: "+srv.URL+"\nworkspace_id: w1\nproduct_id: p1\nrepo: kogen-build\ntoken_env: STUDIO_RULES_TOKEN\non_unavailable: hold\n")
	e.run("git", "add", ".kogen/studio-rules.yaml")
	e.run("git", "commit", "-qm", "studio rules yaml")
	e.write(".kogen/local/knowledge/build.md", "r1\n")
	if external {
		e.useExecutor("")
	} else {
		e.approve()
	}
	return e, &hits
}

func TestBuildIgnoresStudioRulesYAML(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		external bool
		resume   bool
	}{
		{name: "native fresh"},
		{name: "external fresh", external: true},
		{name: "native resume", resume: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e, hits := studioRulesForbiddenEnv(t, tc.external)
			rev := &recordingReviewer{}
			var runIDs []string
			var builderPrompt string

			switch {
			case tc.external:
				fx := newFakeExecutor(t, externalWritesApp("candidate\n", harnessUsage(10, 0, 5, 0.01)))
				a := e.build(func(in *Input) {
					in.External = func(role project.Role) (executor.Executor, error) { return fx, nil }
					in.Reviewer = delegate{reviewer: rev}
				})
				if a.exit != 0 {
					t.Fatalf("got exit %d, want 0\n%s\n%s", a.exit, a.shown(), a.errs)
				}
				runIDs = []string{e.onlyRun()}
				if len(fx.tasks) != 1 {
					t.Fatalf("got %d external tasks, want 1", len(fx.tasks))
				}
				builderPrompt = fx.tasks[0].Brief.Stable
			case tc.resume:
				id, _ := e.interruptedAtRequest(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "red\n"}))
				e.prov.replace(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
				r := e.resume(id, func(in *ResumeInput) { in.Reviewer = delegate{reviewer: rev} })
				if r.exit != 0 {
					t.Fatalf("got resume exit %d, want 0\n%s\n%s", r.exit, r.shown(), r.errs)
				}
				runIDs = e.runIDs()
				reqs := e.prov.requests()
				if len(reqs) == 0 {
					t.Fatal("got 0 provider requests, want at least 1")
				}
				builderPrompt = jsonText(reqs[len(reqs)-1])
			default:
				e.prov.then(landScript(e.prov)...)
				a := e.build(func(in *Input) { in.Reviewer = delegate{reviewer: rev} })
				if a.exit != 0 {
					t.Fatalf("got exit %d, want 0\n%s\n%s", a.exit, a.shown(), a.errs)
				}
				runIDs = []string{e.onlyRun()}
				reqs := e.prov.requests()
				if len(reqs) == 0 {
					t.Fatal("got 0 provider requests, want at least 1")
				}
				builderPrompt = jsonText(reqs[0])
			}

			if got := hits.Load(); got != 0 {
				t.Fatalf("studio rules HTTP requests: got %d, want 0", got)
			}
			cacheDir := filepath.Join(e.root, ".kogen/local/studio-rules")
			if _, err := os.Stat(cacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("studio-rules cache stat error: got %v, want %v", err, os.ErrNotExist)
			}
			if !strings.Contains(builderPrompt, "# Knowledge for the Build phase (.kogen/local/knowledge/build.md)\n\nr1\n") &&
				!strings.Contains(builderPrompt, "# Knowledge for the Build phase (.kogen/local/knowledge/build.md)\\n\\nr1\\n") {
				t.Fatalf("builder prompt missing pinned r1 from build.md: got %q", builderPrompt)
			}
			for _, id := range runIDs {
				res := e.result(id)
				if v, ok := res["studio_rules"]; ok {
					t.Fatalf("run %s result.json studio_rules: got %v, want omitted", id, v)
				}
			}
			inputs := rev.seen()
			if len(inputs) != 1 {
				t.Fatalf("review inputs: got %d, want 1", len(inputs))
			}
			if got := inputs[0].Evidence.Diagnostic; len(got) != 0 {
				t.Fatalf("review.Input.Evidence.Diagnostic: got %v, want empty", got)
			}
		})
	}
}

func TestOpeningBriefIncludesOnlyBuildKnowledgeWhenPresent(t *testing.T) {
	t.Parallel()
	for _, present := range []bool{false, true} {
		name := "absent"
		if present {
			name = "present"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			text := "# Local principles\n\n" + strings.Repeat("Keep é and `code` verbatim.\n", 600) + "last line without newline"
			if present {
				e.write(".kogen/local/knowledge/build.md", text)
			}
			e.write(".kogen/local/knowledge/shape.md", "SHAPE-ONLY-KNOWLEDGE")
			e.write(".kogen/local/knowledge/review.md", "REVIEW-ONLY-KNOWLEDGE")
			before := e.head()
			e.prov.then(landScript(e.prov)...)
			a := e.build()
			if a.exit != 0 {
				t.Fatalf("exit %d\n%s\n%s", a.exit, a.shown(), a.errs)
			}
			if e.head() == before {
				t.Fatal("Build did not commit")
			}
			first := e.prov.requests()[0]["input"].([]any)[0].(map[string]any)
			blocks := first["content"].([]any)
			stable := blocks[0].(map[string]any)["text"].(string)
			intent := e.read(project.IntentMDPath(testSlug))
			contains(t, "stable", stable, intent)
			heading := "# Knowledge for the Build phase (.kogen/local/knowledge/build.md)\n\n"
			if present {
				contains(t, "stable", stable, "```markdown\n"+intent+"```\n\n"+heading+text+"\n\n# Acceptance feature (")
			} else if strings.Contains(stable, heading) {
				t.Fatal("absent file added a knowledge section")
			}
			for _, req := range e.prov.requests() {
				wire := jsonText(req)
				if strings.Contains(wire, "SHAPE-ONLY-KNOWLEDGE") || strings.Contains(wire, "REVIEW-ONLY-KNOWLEDGE") {
					t.Fatal("another phase's knowledge reached the provider")
				}
			}
		})
	}
}
