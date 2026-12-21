package build

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/record"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/tools"
)

// runRecorder writes Kogen's run record (`.kogen/local/records/<id>.ndjson`) beside the run
// log. It only observes: a failure to write the record never changes a Build's behavior.
type runRecorder struct {
	w     *record.Writer
	roles map[string]project.Role

	mu       sync.Mutex
	cmds     map[string]string
	calls    map[string]time.Time
	turn     time.Time // start of the current builder round or last review boundary
	resetsAt time.Time // when the last reported rate limit resets
	result   func(map[string]any)
	round    func() int // the builder round in progress
}

// recordOpen is what a run record's first line needs.
type recordOpen struct {
	Command, Intent, Parent, Root, Version, Head string
	Config                                       *project.Config
	Executors                                    map[string]executorIdentity
}

type executorIdentity struct{ Name, Version string }

func (r *Run) openRecord(root string, o recordOpen) {
	if r == nil {
		return
	}
	lineup := map[string]record.LineupEntry{}
	roles := map[string]project.Role{}
	cmds := map[string]string{}
	if o.Config != nil {
		for _, c := range o.Config.Checks {
			cmds[c.Name] = c.Run
		}
		for name, role := range o.Config.Models {
			roles[name] = role
			entry := record.LineupEntry{Tool: "native", ToolVersion: o.Version, Model: role.Model, Effort: role.Effort}
			if role.External() {
				entry.Tool, entry.ToolVersion = role.Executor, ""
			}
			if id, ok := o.Executors[name]; ok && id.Name != "" {
				entry.Tool, entry.ToolVersion = id.Name, id.Version
			}
			lineup[name] = entry
		}
	}
	w, err := record.Open(root, record.Options{
		Run: r.ID, Command: o.Command, Intent: o.Intent, Parent: o.Parent, Root: o.Root,
		KogenVersion: o.Version, Lineup: lineup, HEAD: o.Head,
	})
	if err != nil || w == nil {
		return
	}
	r.rec = &runRecorder{w: w, roles: roles, cmds: cmds, calls: map[string]time.Time{}, turn: time.Now()}
}

// recorder is the open run record, or nil.
func (r *Run) recorder() *runRecorder {
	if r == nil {
		return nil
	}
	return r.rec
}

func (rr *runRecorder) emit(stage, name string, fields map[string]any) {
	if rr == nil {
		return
	}
	_ = rr.w.Event(stage, name, fields)
}

func countAny(n *int) any {
	if n == nil {
		return nil
	}
	return *n
}

func milliseconds(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

func (rr *runRecorder) markTurn() {
	if rr == nil {
		return
	}
	rr.mu.Lock()
	rr.turn = time.Now()
	rr.mu.Unlock()
}

func (rr *runRecorder) sinceTurn() int64 {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	return time.Since(rr.turn).Milliseconds()
}

func (rr *runRecorder) checkCmd(name string, event map[string]any) string {
	if c, _ := event["command"].(string); c != "" {
		return c
	}
	rr.mu.Lock()
	defer rr.mu.Unlock()
	return rr.cmds[name]
}

func numberFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// observe derives the contract's standard events from one run-log event and appends the
// event itself, unchanged, to the record.
func (rr *runRecorder) observe(event map[string]any) {
	if rr == nil {
		return
	}
	name, _ := event["event"].(string)
	rr.emit("", name, event)
	role, _ := event["role"].(string)
	if role == "" {
		role = "build"
	}
	switch name {
	case "command":
		n, _ := event["name"].(string)
		c, _ := event["command"].(string)
		rr.mu.Lock()
		rr.cmds[n] = c
		rr.mu.Unlock()
	case "command_result":
		n, _ := event["name"].(string)
		rr.emit("verify", "check_run", map[string]any{"name": n, "command": rr.checkCmd(n, event), "wall_ms": milliseconds(event["wall_ms"]),
			"exit": milliseconds(event["status"]), "source": "run"})
	case "check_reuse", "baseline_reuse_receipt":
		n, _ := event["name"].(string)
		rr.emit("verify", "check_run", map[string]any{"name": n, "command": rr.checkCmd(n, event), "wall_ms": 0, "exit": 0, "source": "reused"})
	case "check_plan":
		skipped, _ := event["skipped"].([]map[string]any)
		for _, s := range skipped {
			n, _ := s["name"].(string)
			rr.emit("verify", "check_run", map[string]any{"name": n, "command": rr.checkCmd(n, s), "wall_ms": 0, "exit": 0, "source": "skipped"})
		}
	case "request":
		u, _ := event["usage"].(requestUsage)
		model, _ := event["model"].(string)
		effort, _ := event["effort"].(string)
		round := int64(rr.round())
		if role == "review" {
			round = milliseconds(event["review_round"])
		}
		rr.emit(role, "model_turn", map[string]any{"role": role, "round": round, "model": model, "effort": effort,
			"wall_ms": milliseconds(event["wall_ms"]), "usage": map[string]any{
				"input": countAny(u.Input), "cached": countAny(u.Cached), "write": countAny(u.CacheWrite),
				"output": countAny(u.Output), "reasoning": countAny(u.Reasoning)}})
		rr.markTurn()
	case "executor_round":
		u, _ := event["usage"].(executor.Usage)
		cfg := rr.roles[role]
		model := u.Model
		if model == "" {
			model = cfg.Model
		}
		if model == "" {
			model = "unknown"
		}
		rr.emit(role, "model_turn", map[string]any{"role": role, "round": milliseconds(event["round"]), "model": model,
			"effort": cfg.Effort, "wall_ms": rr.sinceTurn(), "usage": map[string]any{
				"input": countAny(u.Input), "cached": countAny(u.Cached), "write": countAny(u.CacheWrite),
				"output": countAny(u.Output), "reasoning": countAny(u.Reasoning)}})
		rr.markTurn()
	case "executor_tool":
		if event["unanswered"] == true {
			break
		}
		status := "ok"
		switch {
		case event["denied"] == true:
			status = "refused"
		case event["result_error"] == true || event["rejected_before_hook"] == true:
			status = "failed"
		}
		tool, _ := event["name"].(string)
		rr.emit(role, "tool_use", map[string]any{"role": role, "round": milliseconds(event["round"]), "name": tool,
			"elapsed_ms": milliseconds(event["elapsed_ms"]), "status": status})
	case "executor_round_retry":
		rr.emit(role, "wait", map[string]any{"kind": "backoff", "wall_ms": milliseconds(event["wait_ms"])})
	}
	if info, ok := event["rate_limit_info"].(map[string]any); ok {
		rr.allowance(info)
	}
}

func (rr *runRecorder) allowance(info map[string]any) {
	if f, ok := numberFloat(info["resetsAt"]); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
		rr.mu.Lock()
		rr.resetsAt = time.Unix(int64(f), 0)
		rr.mu.Unlock()
	}
	name, _ := info["rateLimitType"].(string)
	if name == "" {
		return
	}
	fraction, ok := numberFloat(info["utilization"])
	if !ok || math.IsNaN(fraction) || math.IsInf(fraction, 0) {
		return
	}
	rr.emit("build", "allowance", map[string]any{"name": name, "fraction": fraction})
}

// limitWait records a round that stopped on the builder's usage limit: the time until the
// reported reset, or zero when none was reported.
func (rr *runRecorder) limitWait() {
	if rr == nil {
		return
	}
	rr.mu.Lock()
	var ms int64
	if !rr.resetsAt.IsZero() {
		ms = max(0, time.Until(rr.resetsAt).Milliseconds())
	}
	rr.mu.Unlock()
	rr.emit("build", "wait", map[string]any{"kind": "limit", "wall_ms": ms})
}

// parkedWait records the time a resumed Build waited since its parent's last record line.
func (rr *runRecorder) parkedWait(root, parent string) {
	if rr == nil {
		return
	}
	var ms int64
	path := filepath.Join(root, ".kogen", "local", "records", parent+".ndjson")
	if f, err := os.Open(path); err == nil {
		last := ""
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<26)
		for sc.Scan() {
			if t := strings.TrimSpace(sc.Text()); t != "" {
				last = t
			}
		}
		f.Close()
		var line struct {
			At string `json:"at"`
		}
		if json.Unmarshal([]byte(last), &line) == nil {
			if t, err := time.Parse("2006-01-02T15:04:05.000000Z", line.At); err == nil {
				ms = max(0, time.Since(t).Milliseconds())
			}
		}
	} else if info, err := os.Stat(filepath.Join(root, ".kogen", "local", "runs", parent, "result.json")); err == nil {
		ms = max(0, time.Since(info.ModTime()).Milliseconds())
	}
	rr.emit("resume", "wait", map[string]any{"kind": "parked", "wall_ms": ms})
}

// toolStarted notes when a native tool call begins; toolEnded records it.
func (rr *runRecorder) toolStarted(call tools.Call) {
	if rr == nil {
		return
	}
	rr.mu.Lock()
	rr.calls[fmt.Sprint(call.CallID())] = time.Now()
	rr.mu.Unlock()
}

func (rr *runRecorder) toolEnded(role string, round int, call tools.Call, status string) {
	if rr == nil {
		return
	}
	rr.mu.Lock()
	id := fmt.Sprint(call.CallID())
	started, ok := rr.calls[id]
	delete(rr.calls, id)
	rr.mu.Unlock()
	var elapsed int64
	if ok {
		elapsed = time.Since(started).Milliseconds()
	}
	rr.emit(role, "tool_use", map[string]any{"role": role, "round": round, "name": call.Name, "elapsed_ms": elapsed, "status": status})
}

// nativeToolStatus is the verdict the progress line shows, with a refusal told from a failure.
func nativeToolStatus(name, text string) string {
	switch {
	case strings.HasPrefix(text, "refused:"):
		return "refused"
	case strings.HasPrefix(text, "error:"):
		return "failed"
	case name == "shell":
		if strings.HasPrefix(text, "exit status: ") {
			if !strings.HasPrefix(text, "exit status: 0\n") {
				return "failed"
			}
			return "ok"
		}
		var envelope struct {
			Status     string `json:"status"`
			ExitStatus int    `json:"exit_status"`
		}
		if json.Unmarshal([]byte(text), &envelope) == nil && envelope.Status == "completed" && envelope.ExitStatus != 0 {
			return "failed"
		}
	}
	return "ok"
}

// reviewToolEnded records a native reviewer's tool call from its boundary: the call ran
// since the last request or boundary.
func (rr *runRecorder) reviewToolEnded(round int, done map[string]any, result any) {
	if rr == nil || done == nil {
		return
	}
	name, _ := done["name"].(string)
	if name == "" {
		return
	}
	text, _ := result.(string)
	rr.emit("review", "tool_use", map[string]any{"role": "review", "round": round, "name": name,
		"elapsed_ms": rr.sinceTurn(), "status": nativeToolStatus(name, text)})
	rr.markTurn()
}

// recordRound records one builder round. feedback is the text the builder received at its
// start (empty for the first round).
func (b *Attempt) recordRound(n int, started time.Time, passBefore int, feedback string) {
	rr := b.Run.recorder()
	if rr == nil {
		return
	}
	gates := []any{}
	if p := b.LastPass; p != nil && p.N > passBefore {
		for _, c := range p.Setup {
			gates = append(gates, map[string]any{"name": c.Name, "exit": c.Status})
		}
		if p.Acceptance != nil {
			gates = append(gates, map[string]any{"name": "acceptance", "exit": p.Acceptance.Status})
		}
		for _, c := range p.Checks {
			gates = append(gates, map[string]any{"name": c.Name, "exit": c.Status})
		}
	}
	var fb any
	if n >= 2 && feedback != "" {
		text := feedback
		sum := sha256.Sum256([]byte(text))
		if path, err := rr.w.File("feedback-round-"+strconv.Itoa(n)+".txt", []byte(text)); err == nil {
			fb = map[string]any{"file": path, "sha256": hex.EncodeToString(sum[:])}
		}
	}
	rr.emit("build", "round", map[string]any{"n": n, "wall_ms": time.Since(started).Milliseconds(), "gates": gates, "feedback": fb})
}

// openRecord opens this Attempt's run record; the ending that writes result.json closes it.
func (b *Attempt) openRecord(command, parent, rootRun, version string) {
	o := recordOpen{Command: command, Intent: b.Slug, Parent: parent, Root: rootRun, Version: version, Head: b.Start, Config: b.Config,
		Executors: map[string]executorIdentity{}}
	if b.ext != nil {
		o.Executors["build"] = executorIdentity{b.ext.desc.Name, b.ext.desc.Version}
	} else if x := b.Executor; x != nil {
		o.Executors["build"] = executorIdentity{x.Name, x.Version}
	}
	if d, ok := b.deps.Reviewer.(delegate); ok && d.exec.Name != "" {
		o.Executors["review"] = d.exec
	}
	if x := b.ReviewExecutor; x != nil {
		o.Executors["review"] = executorIdentity{x.Name, x.Version}
	}
	b.Run.openRecord(b.Root, o)
	if rr := b.Run.recorder(); rr != nil {
		rr.result = b.closeRecord
		rr.round = b.recRoundNo
		b.recRoundStart = time.Now()
	}
}

// closeRecord records the candidate's changes against the start tree and closes the record
// with the outcome `result.json` states.
func (b *Attempt) closeRecord(result map[string]any) {
	rr := b.Run.recorder()
	if rr == nil {
		return
	}
	b.finishRound()
	if tree, err := snapshotTree(b.repo, b.Start, b.Excluded); err == nil {
		if out, err := b.repo.OK("diff", "--numstat", b.StartTree, tree); err == nil {
			var files, added, deleted int
			for _, line := range strings.Split(out, "\n") {
				f := strings.Fields(line)
				if len(f) < 3 {
					continue
				}
				files++
				a, _ := strconv.Atoi(f[0])
				d, _ := strconv.Atoi(f[1])
				added, deleted = added+a, deleted+d
			}
			rr.emit("", "changes", map[string]any{"files": files, "added": added, "deleted": deleted})
		}
	}
	outcome, _ := result["outcome"].(string)
	out := record.Outcome{Outcome: outcome, FirstError: b.firstError()}
	if stop, ok := result["terminal_stop"].(map[string]any); ok {
		if reason, ok := stop["reason"].(map[string]any); ok {
			category, _ := reason["category"].(string)
			kind, _ := reason["kind"].(string)
			out.ErrorClass = category + "/" + kind
		}
		out.FailedStage, _ = stop["phase"].(string)
	}
	_ = rr.w.Close(out)
}

// firstError is the first blocker or error line of a stopped Build.
func (b *Attempt) firstError() string {
	var text string
	switch {
	case b.Blocker != nil:
		text, _ = b.Blocker["reason"].(string)
	case b.facts != nil && b.facts.failure != nil:
		text = b.facts.failure.Detail
		if strings.TrimSpace(text) == "" {
			text = b.facts.failure.Class + "/" + b.facts.failure.Reason
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// finishRound records the builder round in progress, once.
func (b *Attempt) finishRound() {
	if done := b.roundDone; done != nil {
		b.roundDone = nil
		done()
	}
}

// recordedUserText is the text of a conversation's final item when it is a user message.
func recordedUserText(input []any) string {
	if len(input) == 0 {
		return ""
	}
	m, _ := input[len(input)-1].(map[string]any)
	if m["role"] != "user" {
		return ""
	}
	text, _ := m["content"].(string)
	return text
}

// recRoundNo is the number of the builder round in progress, as the record counts it: the
// external executor's rounds, or the native builder's goal iterations.
func (b *Attempt) recRoundNo() int {
	if b.ext != nil {
		return b.Round
	}
	return b.recRounds + 1
}
