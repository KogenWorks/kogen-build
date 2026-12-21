package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/record"
	"github.com/KogenAI/kogen-executor/executor"
)

func readRecordLines(t *testing.T, root, id string) []map[string]any {
	t.Helper()
	path := filepath.Join(root, ".kogen", "local", "records", id+".ndjson")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read run record %s: %v", path, err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode %s line %q: %v", path, line, err)
		}
		out = append(out, m)
	}
	return out
}

func findRecordEvents(lines []map[string]any, name string) []map[string]any {
	var out []map[string]any
	for _, l := range lines {
		if l["event"] == name {
			out = append(out, l)
		}
	}
	return out
}

func TestExternalRunRecordEventsLineupChangesAndUnchangedOutputs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	e.setRole("review", "  review:\n    executor: claude-code\n    model: claude-sonnet-5-5\n    effort: low\n")
	e.run("git", "commit", "-qm", "external review role")
	e.approve()

	inTok, caTok, cwTok, outTok, rsTok := 120, 30, 15, 40, 5
	resetAt := float64(time.Now().Add(2 * time.Minute).Unix())
	f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		usage := executor.Usage{
			Input: &inTok, Cached: &caTok, CacheWrite: &cwTok, Output: &outTok, Reasoning: &rsTok,
			State: executor.UsageComplete, Source: executor.UsageHarness, Model: "claude-sonnet-5-5",
		}
		return externalWritesApp("line1\nline2\n", usage)(n, ctx, root, in)
	})
	f.desc.Capabilities.Roles = []string{executor.RoleBuild, executor.RoleReview}
	f.desc.RoleCapabilities = map[string]executor.RoleCapabilities{
		executor.RoleReview: {
			Resume: executor.ResumeNone, Continuation: true, Usage: executor.UsageHarness,
			Prevention: []string{executor.PreventPreToolWrite}, MaxRounds: 6,
		},
	}
	f.events = []map[string]any{
		{"event": "executor_round_retry", "role": "build", "wait_ms": int64(250)},
		{"event": "executor_tool", "role": "build", "round": 1, "name": "Edit", "elapsed_ms": int64(7), "denied": true},
		{"event": "executor_tool", "role": "build", "round": 1, "name": "Bash", "elapsed_ms": int64(11), "result_error": true},
		{"event": "executor_tool", "role": "build", "round": 1, "name": "Write", "elapsed_ms": int64(3)},
		{"event": "executor_round", "role": "build", "round": 1, "rate_limit_info": map[string]any{
			"rateLimitType": "five_hour", "utilization": float64(0.42), "resetsAt": resetAt,
		}},
	}
	a := e.build(func(in *Input) {
		in.KogenVersion = "test-ver"
		in.Reviewer = nil
		in.External = func(role project.Role) (executor.Executor, error) {
			if role.Executor == "claude-code" && role.Effort == "low" {
				return approveExec{desc: f.desc}, nil
			}
			return f, nil
		}
	})
	if a.exit != 0 || a.err != nil {
		t.Fatalf("build exit=%d err=%v\n%s", a.exit, a.err, a.shown())
	}
	id := e.onlyRun()
	lines := readRecordLines(t, e.root, id)
	if len(lines) < 2 {
		t.Fatalf("got %d record lines, want >= 2", len(lines))
	}
	start, end := lines[0], lines[len(lines)-1]
	eq(t, "run_start.command", start["command"], any("build"))
	eq(t, "run_start.kogen_version", start["kogen_version"], any("test-ver"))
	lineup, _ := start["lineup"].(map[string]any)
	for _, role := range []string{"build", "review"} {
		entry, _ := lineup[role].(map[string]any)
		eq(t, role+" lineup.tool", entry["tool"], any("claude-code"))
		eq(t, role+" lineup.tool_version", entry["tool_version"], any("fake-claude 9.9.9"))
	}

	if got := findRecordEvents(lines, "wait"); len(got) != 1 || got[0]["kind"] != "backoff" || got[0]["wall_ms"] != float64(250) {
		t.Fatalf("wait events = %v, want single backoff wall_ms=250", got)
	}
	if got := findRecordEvents(lines, "allowance"); len(got) != 1 || got[0]["name"] != "five_hour" || got[0]["fraction"] != float64(0.42) {
		t.Fatalf("allowance events = %v, want five_hour fraction=0.42", got)
	}
	tools := findRecordEvents(lines, "tool_use")
	wantTools := map[string]string{"Edit": "refused", "Bash": "failed", "Write": "ok"}
	for name, wantStatus := range wantTools {
		found := false
		for _, ev := range tools {
			if ev["name"] == name && ev["status"] == wantStatus {
				found = true
			}
		}
		if !found {
			t.Errorf("missing tool_use %s=%s in %v", name, wantStatus, tools)
		}
	}
	if got := findRecordEvents(lines, "changes"); len(got) != 1 || got[0]["files"] != float64(1) || got[0]["added"] != float64(2) || got[0]["deleted"] != float64(1) {
		t.Fatalf("changes events = %v, want files=1 added=2 deleted=1", got)
	}

	eq(t, "run_end.outcome", end["outcome"], any("landed"))
	res := e.result(id)
	execState, _ := res["executor"].(map[string]any)
	execUsage, _ := execState["usage"].(map[string]any)
	revState, _ := res["review_executor"].(map[string]any)
	revUsage, _ := revState["usage"].(map[string]any)
	endUsage, _ := end["usage"].(map[string]any)
	buildUsage, _ := endUsage["build"].(map[string]any)
	reviewUsage, _ := endUsage["review"].(map[string]any)
	for _, k := range []string{"input", "cached", "output", "reasoning"} {
		eq(t, "run_end.usage.build."+k, buildUsage[k], execUsage[k])
		eq(t, "run_end.usage.review."+k, reviewUsage[k], revUsage[k])
	}
	eq(t, "run_end.usage.build.write", buildUsage["write"], any(float64(15)))

	// log.jsonl must not contain run-record-only standard events.
	logRaw, err := os.ReadFile(e.runPath(id, "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{`"event":"run_start"`, `"event":"run_end"`, `"event":"model_turn"`, `"event":"tool_use"`, `"event":"check_run"`, `"event":"changes"`, `"event":"allowance"`} {
		if strings.Contains(string(logRaw), forbidden) {
			t.Errorf("log.jsonl contains run-record event %s", forbidden)
		}
	}
	var cp map[string]any
	cpRaw, err := os.ReadFile(e.runPath(id, "checkpoint.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(cpRaw, &cp); err != nil {
		t.Fatal(err)
	}
	eq(t, "checkpoint.version", cp["version"], any(float64(4)))
}

func TestUsageLimitEmitsLimitWait(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.useExecutor("")
	resetAt := float64(time.Now().Add(30 * time.Second).Unix())
	f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
		return executor.RoundResult{}, executor.Fail(executor.ReasonUsageLimit, "hit usage limit")
	})
	f.events = []map[string]any{
		{"event": "executor_round", "role": "build", "round": 1, "rate_limit_info": map[string]any{
			"rateLimitType": "five_hour", "utilization": json.Number("1.0"), "resetsAt": resetAt,
		}},
	}
	a := e.build(withExecutor(f, nil))
	if a.exit == 0 {
		t.Fatalf("expected nonzero exit on usage limit")
	}
	lines := readRecordLines(t, e.root, e.onlyRun())
	waits := findRecordEvents(lines, "wait")
	found := false
	for _, w := range waits {
		if w["kind"] == "limit" {
			found = true
			if ms, ok := w["wall_ms"].(float64); !ok || ms <= 0 {
				t.Errorf("limit wait wall_ms = %v, want > 0 from resetsAt", w["wall_ms"])
			}
		}
	}
	if !found {
		t.Fatalf("wait events = %v, want kind=limit", waits)
	}
}

func TestRecoverAppendsRunRecord(t *testing.T) {
	t.Parallel()
	e, id := blocked(t, "printf 'candidate\n' > app.txt")
	before := readRecordLines(t, e.root, id)
	output := filepath.Join(physical(t, t.TempDir()), "recovered")
	r := e.recover(id, output)
	if r.exit != 0 || r.err != nil {
		t.Fatalf("recover exit=%d err=%v\n%s", r.exit, r.err, r.shown())
	}
	after := readRecordLines(t, e.root, id)
	if len(after) <= len(before) {
		t.Fatalf("recover record lines = %d, want > %d", len(after), len(before))
	}
	added := after[len(before):]
	eq(t, "recover run_start.command", added[0]["command"], any("resume"))
	eq(t, "recover run_start.run", added[0]["run"], any(id))
	last := added[len(added)-1]
	eq(t, "recover run_end.event", last["event"], any("run_end"))
	eq(t, "recover run_end.outcome", last["outcome"], any("recovered"))

	// Second Recover on the same output directory is refused and records outcome=refused.
	r2 := e.recover(id, output)
	if r2.exit == 0 {
		t.Fatalf("expected second recover to fail")
	}
	afterRefuse := readRecordLines(t, e.root, id)
	lastRefuse := afterRefuse[len(afterRefuse)-1]
	eq(t, "refused recover outcome", lastRefuse["outcome"], any("refused"))
	eq(t, "refused recover failed_stage", lastRefuse["failed_stage"], any("recover"))
	if ec, _ := lastRefuse["error_class"].(string); !strings.Contains(ec, "/") {
		t.Errorf("refused recover error_class = %q, want category/kind", ec)
	}
}

func TestCheckRunCommandsAndNativeToolStatus(t *testing.T) {
	t.Parallel()
	t.Run("reuse and skipped keep configured commands", func(t *testing.T) {
		root := t.TempDir()
		r := &Run{ID: "chk1"}
		r.openRecord(root, recordOpen{
			Command: "build", Intent: "slug", Version: "v1", Head: "abc",
			Config: &project.Config{Checks: []project.Check{
				{Name: "basechk", Run: "go vet ./..."},
				{Name: "skipchk", Run: "go test ./pkg"},
			}},
		})
		r.rec.observe(map[string]any{"event": "baseline_reuse_receipt", "name": "basechk", "reuse_sha256": "abc"})
		r.rec.observe(map[string]any{"event": "check_plan", "pass": 1, "skipped": []map[string]any{{"name": "skipchk", "reason": "no_changed_path_matches"}}})
		_ = r.rec.w.Close(record.Outcome{Outcome: "landed"})
		lines := readRecordLines(t, root, "chk1")
		checks := findRecordEvents(lines, "check_run")
		got := map[string][2]string{}
		for _, c := range checks {
			n, _ := c["name"].(string)
			src, _ := c["source"].(string)
			cmd, _ := c["command"].(string)
			got[n] = [2]string{src, cmd}
		}
		if got["basechk"] != [2]string{"reused", "go vet ./..."} {
			t.Errorf("basechk = %v, want [reused go vet ./...]", got["basechk"])
		}
		if got["skipchk"] != [2]string{"skipped", "go test ./pkg"} {
			t.Errorf("skipchk = %v, want [skipped go test ./pkg]", got["skipchk"])
		}
	})

	t.Run("nativeToolStatus matches shell text and json envelope", func(t *testing.T) {
		cases := []struct {
			name string
			tool string
			text string
			want string
		}{
			{"ok text", "write_file", "wrote app.txt", "ok"},
			{"refused", "write_file", "refused: protected path", "refused"},
			{"error", "read_file", "error: file not found", "failed"},
			{"shell exit 0", "shell", "exit status: 0\nok", "ok"},
			{"shell exit 2", "shell", "exit status: 2\nboom", "failed"},
			{"shell json exit 0", "shell", `{"status":"completed","exit_status":0}`, "ok"},
			{"shell json exit 1", "shell", `{"status":"completed","exit_status":1}`, "failed"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := nativeToolStatus(tc.tool, tc.text); got != tc.want {
					t.Errorf("nativeToolStatus(%q, %q) = %q, want %q", tc.tool, tc.text, got, tc.want)
				}
			})
		}
	})

	t.Run("native refused write_file recorded as refused", func(t *testing.T) {
		e := newEnv(t)
		e.prov.then(e.prov.calls(
			"write_file", map[string]any{"path": ".kogen/project.yaml", "content": "bad: true\n"},
			"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		))
		a := e.build()
		if a.exit != 0 {
			t.Fatalf("build exit=%d err=%v\n%s", a.exit, a.err, a.shown())
		}
		lines := readRecordLines(t, e.root, e.onlyRun())
		idx := slices.IndexFunc(lines, func(ev map[string]any) bool {
			return ev["event"] == "tool_use" && ev["name"] == "write_file" && ev["status"] == "refused"
		})
		if idx < 0 {
			t.Fatalf("expected refused write_file tool_use in %v", findRecordEvents(lines, "tool_use"))
		}
		end := lines[len(lines)-1]
		tc, _ := end["tool_calls"].(map[string]any)
		bc, _ := tc["build"].(map[string]any)
		wf, _ := bc["write_file"].(map[string]any)
		eq(t, "run_end.tool_calls.build.write_file.refused", wf["refused"], any(float64(1)))
	})
}

type approveExec struct{ desc executor.Descriptor }

func (a approveExec) Describe() executor.Descriptor { return a.desc }
func (a approveExec) Start(_ context.Context, _ executor.Task, _ executor.Sink) (executor.Session, error) {
	return approveSession{desc: a.desc}, nil
}

type approveSession struct{ desc executor.Descriptor }

func (s approveSession) Round(_ context.Context, _ executor.Input) (executor.RoundResult, error) {
	return executor.RoundResult{
		Ending: executor.EndFinish,
		Handle: s.Handle(),
		Usage: executor.Usage{
			Input: intp(10), Cached: intp(2), Output: intp(3), Reasoning: intp(1),
			State: executor.UsageComplete, Source: executor.UsageHarness, Model: "claude-sonnet-5-5",
		},
		Structured: json.RawMessage(`{"verdict":"approve","findings":[],"requirements":[]}`),
	}, nil
}
func (s approveSession) Handle() executor.Handle {
	return executor.Handle{Executor: s.desc.Name, Version: s.desc.Version, SessionID: "rev-1", Resume: executor.ResumeNone}
}
func (s approveSession) Close() error { return nil }
