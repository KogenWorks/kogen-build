package build

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/sys"
)

// localFacts publishes the integration records of one Build under `.kogen/local`
// (`facts/<run>.json`, `context.json`, `catalog.json`, `completion.json`) and the package
// facts of its Intent. They are read by `kogen context`, `intent list` and `intent inspect`;
// they are never approval or continuation authority.
type localFacts struct {
	root     string
	checkout project.CheckoutFacts
	record   map[string]any
	failure  *sys.Error
	clock    *phaseClock
}

// phaseClock times the phase a Build is in; a change of phase logs its duration.
type phaseClock struct {
	phase   string
	started time.Time
	at      string
}

// lockOwner is this process as the holder of the Build lock: pid, start time as `ps` prints
// it, and the lock's owner token (nil when no lock is held).
func lockOwner(root string) map[string]any {
	pid := strconv.Itoa(os.Getpid())
	birth := ""
	if out, err := exec.Command("ps", "-p", pid, "-o", "lstart=").Output(); err == nil {
		birth = strings.TrimSpace(string(out))
	}
	var token any
	if lockPID, t, held := git.LockOwner(git.BuildLockPath(root)); held && lockPID == pid && t != "" {
		token = t
	}
	return map[string]any{"pid": pid, "birth": birth, "token": token}
}

// startFacts records a new run: `parent` and `rootRun` are empty for a first run.
func startFacts(root, slug string, run *Run, cfg *project.Config, parent, rootRun string) (*localFacts, error) {
	c, err := project.Checkout(root)
	if err != nil {
		return nil, err
	}
	var resumedFrom any
	if parent != "" {
		resumedFrom = parent
	}
	if rootRun == "" {
		rootRun = run.ID
	}
	// Provenance is descriptive evidence, not a prerequisite or a replacement Config.
	var modelSources map[string]string
	if lineup, err := project.LoadModels(root); err == nil {
		modelSources = lineup.Sources
	}
	now := time.Now()
	f := &localFacts{root: root, checkout: c, clock: &phaseClock{phase: "startup", started: now, at: isoTime(now)}}
	f.record = map[string]any{
		"model_sources":      modelSources,
		"checkout_id":        c.ID,
		"slug":               slug,
		"run_id":             run.ID,
		"resumed_from":       resumedFrom,
		"root_run":           rootRun,
		"started_at":         isoTime(now),
		"state":              "active",
		"phase":              "startup",
		"verification_pass":  nil,
		"verification":       []any{},
		"reviews":            []any{},
		"reason":             nil,
		"blockers":           []any{},
		"commit":             nil,
		"resume_status":      "requires_validation",
		"owner":              lockOwner(root),
		"evidence_truncated": false,
		"locations": map[string]any{
			"candidate":  root,
			"run_dir":    run.Dir,
			"log":        run.LogPath,
			"checkpoint": filepath.Join(run.Dir, "checkpoint.json"),
		},
		"evidence_locations": map[string]any{"run_dir": run.Dir, "log": run.LogPath},
	}
	if err := f.publish(c); err != nil {
		return nil, err
	}
	return f, nil
}

// inherit carries the verification and review summaries of the previous run (the last 20
// entries recorded) into this run's record, then adds the checkpointed last pass and review.
func (f *localFacts) inherit(b *Attempt, previous *Run) {
	if bytes, err := os.ReadFile(filepath.Join(b.Root, ".kogen/local/facts", previous.ID+".json")); err == nil {
		value, err := decodeJSONNumbers(bytes)
		old, ok := value.(map[string]any)
		if err == nil && ok && old != nil {
			for _, key := range []string{"verification", "reviews"} {
				var entries []any
				if list, ok := old[key].([]any); ok {
					list = list[max(0, len(list)-20):]
					for _, e := range list {
						m, ok := e.(map[string]any)
						if !ok {
							continue
						}
						kept := map[string]any{}
						for _, k := range []string{"n", "green", "tree", "failing", "not_run", "verdict", "findings", "path"} {
							if v, ok := m[k]; ok && v != nil {
								kept[k] = v
							}
						}
						entries = append(entries, kept)
					}
				}
				if entries == nil {
					entries = []any{}
				}
				f.record[key] = entries[max(0, len(entries)-20):]
			}
		}
	}
	if b.LastPass != nil {
		f.evidence("verification", passSummary(b), b.LastPass.N, previous.Dir)
	}
	if b.LastReview != nil && b.LastReview.Verdict != "pending" {
		f.evidence("reviews", reviewSummary(b), b.LastReview.N, previous.Dir)
	}
}

func (f *localFacts) fail(e *sys.Error) { f.failure = e }

func passSummary(b *Attempt) map[string]any {
	p := b.LastPass
	return map[string]any{"n": p.N, "green": p.Green, "tree": p.Tree, "failing": core.NonNil(p.Failing), "not_run": core.NonNil(p.NotRun)}
}

func reviewSummary(b *Attempt) map[string]any {
	r := b.LastReview
	findings := r.Findings
	if findings == nil {
		findings = []map[string]any{}
	}
	return map[string]any{"n": r.N, "verdict": r.Verdict, "findings": findings}
}

// blockers are the reasons a Build cannot simply continue.
func (f *localFacts) blockers(b *Attempt, outcome string) []any {
	switch {
	case b.Blocker != nil:
		return []any{b.Blocker}
	case b.LastReview != nil && b.LastReview.Verdict == "changes":
		var out []any
		for _, finding := range b.LastReview.Findings {
			if finding["severity"] == "blocking" {
				m := map[string]any{}
				for k, v := range finding {
					m[k] = v
				}
				m["paths"] = []any{finding["path"]}
				out = append(out, m)
			}
		}
		if out == nil {
			out = []any{}
		}
		return out
	case outcome != "" && slices.Contains([]string{StageStartup, StageTool, StageCommit}, b.Continuation.Stage):
		return []any{map[string]any{
			"reason": "unsafe_boundary",
			"detail": "uncertain " + b.Continuation.Stage + " boundary; inspect effects and obtain fresh exact approval for a new Build",
			"paths":  []any{filepath.Join(b.Run.Dir, "checkpoint.json")},
		}}
	case outcome != "" && f.failure != nil:
		lines := make([]any, len(f.failure.Lines))
		for i, l := range f.failure.Lines {
			lines[i] = l
		}
		return []any{map[string]any{"class": f.failure.Class, "reason": f.failure.Reason, "detail": f.failure.Detail, "paths": lines}}
	}
	return []any{}
}

// CheckpointBuilderRefusal lets Inspect correct older facts without opening
// a Build or validating a resume. An empty reason is not authorization.
func CheckpointBuilderRefusal(path string) (string, error) {
	raw, err := readBounded(path)
	if err != nil {
		return "", err
	}
	var doc struct {
		State State `json:"state"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", err
	}
	if doc.State.Continuation.Stage == "" || (doc.State.Executor != nil && doc.State.Executor.Name == "") {
		return "", fmt.Errorf("missing builder executor or continuation stage")
	}
	b := Attempt{State: doc.State}
	if why := b.builderResumeRefusal(); why != "" {
		return why, nil
	}
	if b.externalReviewStage() {
		intent, err := stateIntent(&b.State)
		if err != nil {
			return "", err
		}
		b.model = intent.Model
		if why := b.externalReviewRefusal(); why != "" {
			return why, nil
		}
	}
	return "", nil
}

// update publishes the record after a change of phase or outcome (an empty argument keeps
// the current phase; no outcome means the Build is active).
func (f *localFacts) update(b *Attempt, phase, outcome string) error {
	r := f.record
	if r == nil || r["run_id"] != b.Run.ID {
		return nil
	}
	if b.StageProgress != nil {
		r["stage_progress"] = b.StageProgress.Value()
	}
	// External roles only: each role's own identity, rounds and harness-reported usage. Native
	// records carry no executor fields.
	if b.Executor != nil || b.ReviewExecutor != nil {
		roles := map[string]any{}
		if b.Executor != nil {
			roles["build"] = b.Executor
		}
		if b.ReviewExecutor != nil {
			roles["review"] = b.ReviewExecutor
		}
		r["executors"] = roles
	}
	if phase == "" {
		phase, _ = r["phase"].(string)
	}
	if c := f.clock; c != nil && (c.phase != phase || outcome != "") {
		now := time.Now()
		name := map[string]string{"building": "build", "reviewing": "review"}[c.phase]
		if name == "" {
			name = c.phase
		}
		b.Run.Event(map[string]any{"event": "phase_duration", "phase": name, "timestamp": c.at, "wall_ms": now.Sub(c.started).Milliseconds()})
		if outcome == "" {
			f.clock = &phaseClock{phase: phase, started: now, at: isoTime(now)}
		} else {
			f.clock = nil
		}
	}
	var status string
	switch {
	case b.Blocker != nil:
		status = "unsupported"
	case outcome == "baseline_changed" || outcome == "head_moved" || outcome == "proven_base" || b.Proven != nil && b.reviewBlocked():
		status = "unsupported"
	case slices.Contains([]string{StageStartup, StageTool, StageCommit}, b.Continuation.Stage):
		status = "unsupported"
	case outcome == "":
		status = "requires_validation"
	case b.builderResumeRefusal() != "" || b.externalReviewRefusal() != "":
		status = "unsupported"
	default:
		status = "potentially_available"
	}
	var pass, reason, commit any
	if phase == "verifying" {
		pass = b.Pass
	}
	state := "active"
	if outcome != "" {
		state, reason = outcome, outcome
	}
	if b.Continuation.Commit != "" {
		commit = b.Continuation.Commit
	}
	r["phase"] = phase
	r["verification_pass"] = pass
	r["state"] = state
	r["reason"] = reason
	r["resume_status"] = status
	r["blockers"] = f.blockers(b, outcome)
	r["commit"] = commit
	if b.LastPass != nil {
		f.evidence("verification", passSummary(b), b.LastPass.N, "")
	}
	if b.LastReview != nil && b.LastReview.Verdict != "pending" {
		f.evidence("reviews", reviewSummary(b), b.LastReview.N, "")
	}
	return f.publish(f.checkout)
}

// evidence adds or replaces the summary of one pass or review in the record's list of the
// last 20, pointing at the artifact the summary came from.
func (f *localFacts) evidence(key string, summary map[string]any, n int, artifactDir string) {
	r := f.record
	if artifactDir == "" {
		locations, _ := r["locations"].(map[string]any)
		artifactDir, _ = locations["run_dir"].(string)
	}
	list, _ := r[key].([]any)
	var previous map[string]any
	for _, e := range list {
		if m, ok := e.(map[string]any); ok && sameNumber(m["n"], n) {
			previous = m
			break
		}
	}
	if previous != nil {
		without := map[string]any{}
		for k, v := range previous {
			if k != "path" {
				without[k] = v
			}
		}
		if canonical(without) == canonical(summary) {
			if p, ok := previous["path"].(string); ok {
				artifactDir = filepath.Dir(p)
			}
		}
	}
	var entries []any
	for _, e := range list {
		if m, ok := e.(map[string]any); ok && sameNumber(m["n"], n) {
			continue
		}
		entries = append(entries, e)
	}
	file := fmt.Sprintf("review-%d.json", n)
	if key == "verification" {
		file = fmt.Sprintf("acceptance-%d.ndjson", n)
	}
	path := filepath.Join(artifactDir, file)
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		path = filepath.Join(artifactDir, "log.jsonl")
	}
	entry := map[string]any{"path": path}
	for k, v := range summary {
		entry[k] = v
	}
	entries = append(entries, entry)
	truncated, _ := r["evidence_truncated"].(bool)
	r["evidence_truncated"] = truncated || len(entries) > 20
	r[key] = entries[max(0, len(entries)-20):]
}

func sameNumber(v any, n int) bool {
	switch x := v.(type) {
	case int:
		return x == n
	case float64:
		return x == float64(n)
	case json.Number:
		return x.String() == strconv.Itoa(n)
	}
	return false
}

func canonical(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// publish writes the record and the files derived from it.
func (f *localFacts) publish(c project.CheckoutFacts) error {
	dir := filepath.Join(f.root, ".kogen/local")
	if err := os.MkdirAll(filepath.Join(dir, "facts"), 0o777); err != nil {
		return err
	}
	runID, _ := f.record["run_id"].(string)
	if err := atomicJSON(filepath.Join(dir, "facts", runID+".json"), f.record); err != nil {
		return err
	}
	var active any
	if f.record["state"] == "active" {
		active = pick(f.record, "slug", "run_id", "phase", "verification_pass")
	}
	err := atomicJSON(filepath.Join(dir, "context.json"), map[string]any{
		"schema_version": 1,
		"checkout":       c,
		"active":         active,
		"last_built":     pick(f.record, "slug", "run_id"),
		"owner":          f.record["owner"],
	})
	if err != nil {
		return err
	}
	catalog := map[string]any{}
	if bytes, err := os.ReadFile(filepath.Join(dir, "catalog.json")); err == nil {
		var old map[string]any
		if json.Unmarshal(bytes, &old) == nil {
			for id, r := range old {
				if m, ok := r.(map[string]any); ok && m["checkout_id"] == c.ID {
					catalog[id] = m
				}
			}
		}
	}
	catalog[runID] = pick(f.record, "checkout_id", "slug", "run_id", "started_at", "state", "phase", "resumed_from", "root_run", "resume_status", "owner")
	if err := atomicJSON(filepath.Join(dir, "catalog.json"), catalog); err != nil {
		return err
	}
	var runs []map[string]any
	for _, r := range catalog {
		runs = append(runs, r.(map[string]any))
	}
	slices.SortFunc(runs, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(a["run_id"]), fmt.Sprint(b["run_id"]))
	})
	var resume []map[string]any
	for _, r := range runs {
		if r["resume_status"] != "unsupported" && r["state"] != "landed" && r["state"] != "already_present" {
			resume = append(resume, r)
		}
	}
	return atomicJSON(filepath.Join(dir, "completion.json"), map[string]any{
		"inspect": runs[:min(100, len(runs))],
		"resume":  core.NonNil(resume[:min(100, len(resume))]),
	})
}

func pick(m map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			out[k] = v
		} else {
			out[k] = nil
		}
	}
	return out
}

// atomicJSON writes the JSON of v and a newline to path.tmp and renames it over path.
func atomicJSON(path string, v any) error {
	b, err := core.EncodeJSON(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o666); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
