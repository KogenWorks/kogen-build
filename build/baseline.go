package build

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// The check baseline (AUT-5): every configured check, evaluated in configured order on the
// unchanged tree before the builder edits anything. A nonzero exit is recorded evidence, not a
// refusal and never a waiver: the whole-Intent gate still requires every check to pass before
// landing. Execution errors, interrupts and missing tools keep their own stops.

// Check states of the before/after comparison.
const (
	checkPassed        = "passed"
	checkFailed        = "failed"
	checkFailedExcused = "failed (excused)"
	checkNotRun        = "not run"
)

// checkState is one side of a check's comparison: whether it passed, failed or did not run,
// and for a result its actual status and output.
type checkState struct {
	State           string `json:"state"`
	Status          *int   `json:"status,omitempty"`
	Output          string `json:"output,omitempty"`
	CandidateStatus *int   `json:"candidate_status,omitempty"`
	CandidateRerun  *int   `json:"candidate_rerun_status,omitempty"`
	BaseStatus      *int   `json:"base_status,omitempty"`
	BaseSetupFailed bool   `json:"base_setup_failed,omitempty"`
}

// checkComparison is one configured check, before the Build changed anything and after the
// last whole-Intent verification pass.
type checkComparison struct {
	Name    string     `json:"name"`
	Command string     `json:"command"`
	Before  checkState `json:"before"`
	After   checkState `json:"after"`
	// FailedBeforeAnyEdit is set only for a check that failed on the untouched tree.
	FailedBeforeAnyEdit bool `json:"failed_before_any_edit,omitempty"`
}

// PreFailingCheck identifies a configured check that already failed on the untouched tree.
type PreFailingCheck struct {
	Name                string `json:"name"`
	FailedBeforeAnyEdit bool   `json:"failed_before_any_edit"`
}

func stateOf(r verify.CommandResult) checkState {
	status := r.Status
	if status != 0 {
		return checkState{State: checkFailed, Status: &status, Output: r.Output}
	}
	return checkState{State: checkPassed, Status: &status, Output: r.Output}
}

// baselineRunning is the baseline check in progress: from just before its command event until
// its result returns. It lives on the Attempt only, never in the checkpoint.
type baselineRunning struct {
	name, command string
	started       time.Time
}

// stopRecord is the stop record's account of a Build that ends while a baseline check is in
// progress (nil otherwise), taken when the stop is recorded.
func (b *Attempt) stopRecord() map[string]any {
	r := b.baselineRunning
	if r == nil {
		return nil
	}
	b.baselineRunning = nil
	stopped := time.Now()
	return map[string]any{"name": r.name, "command": r.command, "started_at": isoTime(r.started),
		"stopped_at": isoTime(stopped), "wall_ms": stopped.Sub(r.started).Milliseconds()}
}

// reportBaselineStop keeps the baseline check a stop interrupted for the stop record and prints
// its line.
func (b *Attempt) reportBaselineStop() {
	b.baselineStop = b.stopRecord()
	if m := b.baselineStop; m != nil {
		b.s.Puts(fmt.Sprintf("  stopped during the check baseline: check %s (%s) ran %d ms (started %s)", m["name"], m["command"], m["wall_ms"], m["started_at"]))
	}
}

// recordBaseline evaluates every configured check on the unchanged tree and keeps each
// name, command, exit status and output, in order. A check that exits nonzero does not stop
// the collection. Only an execution error (or an interrupt) does.
func (b *Attempt) recordBaseline(ctx context.Context) error {
	b.CheckBaseline = nil
	b.CheckBaselineTimes = nil
	began := time.Now()
	timings := []any{}
	// The tree and environment of the baseline's checks, before the first and after the last, and
	// the checks that executed (not reused from a receipt) and exited 0. They
	// enter the ledger only when nothing moved while the checks ran.
	var before checkPoint
	pointKnown := false
	if len(b.Config.Checks) > 0 {
		if p, err := b.checkPoint(); err == nil {
			before, pointKnown = p, true
		}
	}
	var executed []verify.CommandResult
	var shadow *baselineShadow
	if len(b.Config.Checks) > 0 {
		shadow = b.reuseShadowBegin(before.tree)
	}
	var findBase func(project.Check, string) (checkResult, bool)
	if pointKnown && shadow != nil {
		b.hostKeys.tree, b.hostKeys.key = before.tree, shadow.wholeKey
		findBase = b.hostBaseFinder(before.tree, shadow.snapshot)
	}
	for i, c := range b.Config.Checks {
		if err := ctx.Err(); err != nil {
			return err
		}
		probe := shadow.probe(c)
		if b.s.Getenv("KOGEN_BASELINE_REUSE") != "off" && probe.hit != nil && !b.reuseShadowOff() {
			b.Run.Event(map[string]any{"event": "baseline_reuse_receipt", "name": c.Name,
				"reuse_sha256": probe.key, "receipt": probe.hit.Log, "saved_wall_ms": probe.hit.WallMS})
			b.CheckBaseline = append(b.CheckBaseline, verify.CommandResult{Name: c.Name, Command: c.Run})
			when := isoTime(time.Now())
			timings = append(timings, map[string]any{"name": c.Name, "started_at": when, "ended_at": when, "wall_ms": 0})
			continue
		}
		if pointKnown && shadow != nil && b.s.Getenv("KOGEN_BASELINE_REUSE") != "off" {
			r, ok := b.hostLedgerFind(c, before.tree, before.envs[i], b.hostKeys.key(c.Run))
			if !ok {
				r, ok = findBase(c, before.envs[i])
			}
			if ok {
				message := "baseline reused: " + c.Name + " " + r.Key
				b.Run.Event(map[string]any{"event": "check_reuse", "name": c.Name, "command": c.Run, "key": r.Key,
					"tree": r.Tree, "pass": b.Pass, "message": message})
				b.s.Progress("kogen: " + message)
				b.CheckBaseline = append(b.CheckBaseline, verify.CommandResult{Name: c.Name, Command: c.Run, Output: r.Output})
				continue
			}
		}
		b.s.Progress(b.phaseProgress("kogen: checking " + c.Name + " before the Build changes anything"))
		b.baselineRunning = &baselineRunning{name: c.Name, command: c.Run, started: time.Now()}
		b.Run.Event(map[string]any{"event": "command", "name": c.Name, "command": c.Run, "before_change": true})
		started := time.Now()
		b.baselineRunning.started = started
		r, err := verify.RunWatched(b.s, c.Name, c.Run, b.Run, func() (sys.Result, error) {
			if c.Run == ":" {
				return sys.Result{}, nil
			}
			return b.s.Run(c.Run, b.Root, sys.Options{Env: toolEnv(b.deps.Tools), KillGroupOnExit: true})
		})
		if err != nil {
			return err
		}
		ended := time.Now()
		b.baselineRunning = nil
		wall := ended.Sub(started).Milliseconds()
		b.Run.Event(map[string]any{"event": "command_result", "name": c.Name, "status": r.Status, "output": Cap(r.Output),
			"started_at": isoTime(started), "ended_at": isoTime(ended), "wall_ms": wall})
		if r.Status == 0 && !isSyntheticCheck(c.Name) {
			b.recordBaselineTime(c.Name, wall)
		}
		shadow.observe(probe, c.Name, r.Status, wall)
		timings = append(timings, map[string]any{"name": c.Name, "started_at": isoTime(started), "ended_at": isoTime(ended), "wall_ms": wall})
		result := verify.CommandResult{Name: c.Name, Command: c.Run, Status: r.Status, Output: verify.Cap(r.Output)}
		b.CheckBaseline = append(b.CheckBaseline, result)
		executed = append(executed, result)
	}
	if pointKnown {
		if after, err := b.checkPoint(); err == nil && after.equal(before) {
			b.recordPassed(before, executed)
		}
	}
	if len(b.CheckBaseline) == 0 {
		return nil
	}
	finished := time.Now()
	failing := b.baselineFailures()
	names := make([]string, 0, len(failing))
	for _, r := range failing {
		names = append(names, r.Name)
	}
	b.Run.Event(map[string]any{"event": "baseline_checks", "checks": len(b.CheckBaseline), "failing": core.NonNil(names),
		"started_at": isoTime(began), "ended_at": isoTime(finished), "wall_ms": finished.Sub(began).Milliseconds(), "timings": timings})
	if len(failing) == 0 {
		return nil
	}
	b.s.Puts(fmt.Sprintf("baseline: %d of %d configured check(s) fail before the Build changes anything; recorded as evidence, "+
		"not as a waiver: every configured check must pass before this Build lands", len(failing), len(b.CheckBaseline)))
	for _, r := range failing {
		b.s.Puts(fmt.Sprintf("  check %s (%s) failed before any edit (status=%d)", r.Name, r.Command, r.Status))
		for _, line := range strings.Split(verify.Diagnostic(r.Output), "\n") {
			b.s.Puts("    " + line)
		}
	}
	return nil
}

func (b *Attempt) baselineFailures() []verify.CommandResult {
	var out []verify.CommandResult
	for _, r := range b.CheckBaseline {
		if r.Status != 0 && !isSyntheticCheck(r.Name) {
			out = append(out, r)
		}
	}
	return out
}

func (b *Attempt) preFailingChecks() []PreFailingCheck {
	failing := b.baselineFailures()
	if len(failing) == 0 {
		return nil
	}
	out := make([]PreFailingCheck, 0, len(failing))
	for _, r := range failing {
		out = append(out, PreFailingCheck{Name: r.Name, FailedBeforeAnyEdit: true})
	}
	return out
}

// comparison is every configured check in configured order with its baseline and its state in
// the last whole-Intent verification pass (nil: no pass yet). A check without a recorded
// baseline or without a result in that pass is "not run": nothing is inferred as unchanged or
// green. It is nil when no baseline was collected.
func (b *Attempt) comparison() []checkComparison {
	b.recordPassReceipts()
	if len(b.CheckBaseline) == 0 {
		return nil
	}
	out := make([]checkComparison, 0, len(b.Config.Checks))
	for i, c := range b.Config.Checks {
		row := checkComparison{Name: c.Name, Command: c.Run, Before: checkState{State: checkNotRun}, After: checkState{State: checkNotRun}}
		if i < len(b.CheckBaseline) && b.CheckBaseline[i].Name == c.Name {
			row.Before = stateOf(b.CheckBaseline[i])
			row.FailedBeforeAnyEdit = row.Before.State == checkFailed
		}
		if r, ok := passCheck(b.LastPass, c.Name); ok {
			if u, excused := b.excusedCheck(c.Name, b.LastPass.N); excused {
				row.After = excusedStateOf(u)
			} else {
				row.After = stateOf(r)
			}
		}
		out = append(out, row)
	}
	return out
}

// passCheck is the result of the check called name in a pass, found by name: a pass lists only
// the checks it has a result for.
func passCheck(p *verify.Pass, name string) (verify.CommandResult, bool) {
	if p == nil {
		return verify.CommandResult{}, false
	}
	for _, r := range p.Checks {
		if r.Name == name {
			return r, true
		}
	}
	return verify.CommandResult{}, false
}

func (b *Attempt) excusedCheck(name string, passN int) (UnreliableCheck, bool) {
	for i := len(b.UnreliableChecks) - 1; i >= 0; i-- {
		u := b.UnreliableChecks[i]
		if u.Name == name && u.Pass == passN {
			return u, true
		}
	}
	return UnreliableCheck{}, false
}

func excusedStateOf(u UnreliableCheck) checkState {
	status := u.CandidateStatus
	candStatus := u.CandidateStatus
	candRerun := u.CandidateRerun
	st := checkState{
		State:           checkFailedExcused,
		Status:          &status,
		Output:          u.CandidateOutput,
		CandidateStatus: &candStatus,
		CandidateRerun:  &candRerun,
		BaseSetupFailed: u.BaseSetupFailed,
	}
	if !u.BaseSetupFailed {
		baseStatus := u.BaseStatus
		st.BaseStatus = &baseStatus
	}
	return st
}

func (s checkState) String() string {
	if s.State == checkFailedExcused && s.CandidateStatus != nil && s.CandidateRerun != nil {
		base := "base=setup failed"
		if !s.BaseSetupFailed && s.BaseStatus != nil {
			base = fmt.Sprintf("base=%d", *s.BaseStatus)
		}
		return fmt.Sprintf("failed (excused; candidate=%d, candidate rerun=%d, %s)",
			*s.CandidateStatus, *s.CandidateRerun, base)
	}
	if s.State == checkFailed && s.Status != nil {
		return fmt.Sprintf("%s (status=%d)", s.State, *s.Status)
	}
	return s.State
}

// comparisonLines is the human account of the comparison, shown whenever the Build ends:
// one line per check, then the actual output of every failure.
func (b *Attempt) comparisonLines() []string {
	rows := b.comparison()
	if len(rows) == 0 {
		return nil
	}
	after := "no verification pass"
	if b.LastPass != nil {
		after = fmt.Sprintf("verification pass %d", b.LastPass.N)
	}
	lines := []string{fmt.Sprintf("  checks, before the Build → after (%s):", after)}
	for i, r := range rows {
		lines = append(lines, fmt.Sprintf("    %d. %s: %s → %s", i+1, r.Name, r.Before, r.After))
		for _, side := range []struct {
			label string
			state checkState
		}{{"before", r.Before}, {"after", r.After}} {
			if side.state.State != checkFailed {
				continue
			}
			lines = append(lines, "       "+side.label+" output:")
			for _, line := range strings.Split(verify.Diagnostic(side.state.Output), "\n") {
				lines = append(lines, "         "+line)
			}
		}
	}
	return lines
}

// comparisonRecord is the comparison as result.json keeps it.
func (b *Attempt) comparisonRecord() map[string]any {
	rows := b.comparison()
	if len(rows) == 0 {
		return nil
	}
	var afterPass any
	if b.LastPass != nil {
		afterPass = b.LastPass.N
	}
	return map[string]any{"after_pass": afterPass, "checks": rows}
}

// baselineText is the baseline for the repair owners' prompts: the actual before-state of every
// check, in order, and the rule that it waives nothing. Empty when every check passed (or none
// is configured), so that Builds without a baseline failure see exactly what they saw before.
func (b *Attempt) baselineText() string {
	if len(b.baselineFailures()) == 0 {
		return ""
	}
	lines := []string{"# Baseline check results (before any edit)", "",
		"These are the actual results of every configured check, in configured order, on the unchanged tree. " +
			"They are diagnostics, not a waiver and not green verification: every configured check must pass on the final tree " +
			"before this Build can land, whether it failed at the start or not, and a check that passes now must not regress. " +
			"Do not remove, weaken or skip any check; repair what the checks report within the approved Intent.", ""}
	for i, r := range b.CheckBaseline {
		st := stateOf(r)
		lines = append(lines, fmt.Sprintf("%d. %s (%s): %s", i+1, r.Name, r.Command, st))
		if st.State == checkFailed {
			for _, line := range strings.Split(verify.Diagnostic(r.Output), "\n") {
				lines = append(lines, "   "+line)
			}
		}
	}
	if names := b.outOfScopePreFailing(); len(names) > 0 {
		lines = append(lines, "", "Out of the approved Intent's scope and already failing before any edit: "+strings.Join(names, ", ")+
			". Do not repair these checks and do not edit unrelated files for them; every other check must still pass, "+
			"and these checks still run. They are not attributed to your candidate.")
	}
	return strings.Join(lines, "\n") + "\n\n"
}

// reviewBaselineMessage tells the independent reviewer the baseline and the actual final
// results of the green pass it reviews, check by check. Nil when there is no baseline failure.
func (b *Attempt) reviewBaselineMessage(pass verify.Pass) []any {
	if len(b.baselineFailures()) == 0 {
		return nil
	}
	lines := []string{"Check baseline and actual final results for this independent review (diagnostic evidence, not approval, not a waiver).",
		fmt.Sprintf("The baseline is the unchanged tree before the Build edited anything; the final results are verification pass %d of the candidate you review.", pass.N),
		"Every configured check must pass for the Build to land. Check by check, in configured order:"}
	for i, r := range b.CheckBaseline {
		final := checkState{State: checkNotRun}
		if fr, ok := passCheck(&pass, r.Name); ok {
			if u, excused := b.excusedCheck(r.Name, pass.N); excused {
				final = excusedStateOf(u)
			} else {
				final = stateOf(fr)
			}
		}
		lines = append(lines, fmt.Sprintf("%d. %s (%s): baseline %s → final %s", i+1, r.Name, r.Command, stateOf(r), final))
		if st := stateOf(r); st.State == checkFailed {
			for _, line := range strings.Split(verify.Diagnostic(r.Output), "\n") {
				lines = append(lines, "   baseline output: "+line)
			}
		}
		if final.State == checkFailed {
			for _, line := range strings.Split(verify.Diagnostic(final.Output), "\n") {
				lines = append(lines, "   final output: "+line)
			}
		}
	}
	return []any{map[string]any{"role": "user", "content": strings.Join(lines, "\n") + "\n"}}
}

// validBaseline is the checkpoint check of the recorded baseline: at most one result per
// configured check, in configured order, with its command.
func validBaseline(s *State) bool {
	if len(s.CheckBaseline) > len(s.Config.Checks) {
		return false
	}
	for i, r := range s.CheckBaseline {
		c := s.Config.Checks[i]
		if r.Name != c.Name || r.Command != c.Run {
			return false
		}
	}
	return true
}

// outOfScopePreFailing is the names of the checks that failed on the untouched tree and that
// the approved Intent neither names in its requirement scope sections nor ties to its scope
// through the files its command or failure reports. The builder is not asked to repair them.
func (b *Attempt) outOfScopePreFailing() []string {
	scope := intentScopeText(b.IntentText)
	var names []string
	for _, r := range b.baselineFailures() {
		if !textNames(scope, r.Name) && !b.intentNamesFileOf(r.Command+"\n"+r.Output) {
			names = append(names, r.Name)
		}
	}
	return names
}

// intentScopeText returns text with level-2 markdown sections whose trimmed, case-insensitive
// heading is "source comparison" or "tests" removed. All other text, including the preamble,
// Decisions, Proof size, Feasibility, Out of scope, and any other section, is kept.
func intentScopeText(text string) string {
	var out []string
	skip := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "##\t") || strings.TrimRight(line, " \t\r") == "##" {
			heading := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "##")))
			skip = heading == "source comparison" || heading == "tests"
		}
		if !skip {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func (b *Attempt) intentNames(word string) bool {
	return textNames(b.IntentText, word)
}

func textNames(text, word string) bool {
	if text == "" || word == "" {
		return false
	}
	return regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(word) + `($|[^A-Za-z0-9_-])`).MatchString(text)
}

var failingFilePattern = regexp.MustCompile(`[A-Za-z0-9_][A-Za-z0-9_./-]*\.[A-Za-z0-9]+`)

// intentNamesFileOf reports whether the Intent names a file path that the check's command or
// failure output mentions.
func (b *Attempt) intentNamesFileOf(output string) bool {
	for _, f := range failingFilePattern.FindAllString(output, -1) {
		if b.intentNames(strings.TrimPrefix(f, "./")) {
			return true
		}
	}
	return false
}

// preFailingLast makes every out-of-scope pre-failing check run after all other checks, so that
// verification, which stops at the first red, still runs every other check. Nil without such a check.
func (b *Attempt) preFailingLast() map[string][]string {
	oos := b.outOfScopePreFailing()
	if len(oos) == 0 {
		return nil
	}
	deps := map[string][]string{}
	for _, name := range oos {
		for _, c := range b.Config.Checks {
			if !slices.Contains(oos, c.Name) {
				deps[name] = append(deps[name], c.Name)
			}
		}
	}
	return deps
}

// deferPreFailing removes from the pass the checks that failed before any edit and are out of
// the Intent's scope, so that they are neither feedback nor a repair round. It returns the
// reduced pass and the names of those checks still failing in the original.
func (b *Attempt) deferPreFailing(pass verify.Pass) (verify.Pass, []string) {
	oos := b.outOfScopePreFailing()
	if len(oos) == 0 {
		return pass, nil
	}
	var deferred []string
	checks := make([]verify.CommandResult, 0, len(pass.Checks))
	for _, c := range pass.Checks {
		if c.Status != 0 && slices.Contains(oos, c.Name) {
			deferred = append(deferred, c.Name)
			continue
		}
		checks = append(checks, c)
	}
	pass.NotRun = slices.DeleteFunc(slices.Clone(pass.NotRun), func(n string) bool { return slices.Contains(oos, n) })
	if len(deferred) == 0 {
		return pass, nil
	}
	pass.Checks = checks
	pass.Failing = slices.DeleteFunc(slices.Clone(pass.Failing), func(n string) bool { return slices.Contains(deferred, n) })
	if len(pass.Failing) == 0 && len(pass.NotRun) == 0 {
		pass.Green = true
	}
	return pass, deferred
}

// unmet is the goal's unmet list of the pass without out-of-scope pre-failing checks.
func (b *Attempt) unmet(pass verify.Pass) []string {
	reduced, _ := b.deferPreFailing(pass)
	return goalFailures(reduced)
}

// preFailingStop ends the Build with its own non-candidate outcome when nothing but an
// out-of-scope pre-failing check still fails. The candidate's edits and checkpoint stay.
func (b *Attempt) preFailingStop(pass verify.Pass) error {
	reduced, deferred := b.deferPreFailing(pass)
	if len(deferred) == 0 || len(goalFailures(reduced)) > 0 {
		return nil
	}
	b.Run.Event(map[string]any{"event": "repo_pre_failing", "checks": deferred, "pass": pass.N})
	names := strings.Join(deferred, ", ")
	e := sys.Fail("environment", "repo_pre_failing", "the repo's own check "+names+" was failing before the Build and is not attributed to the candidate; "+
		"the acceptance scenarios and every other check pass; edits are left in place and `kogen intent resume "+b.Run.ID+"` continues from the checkpoint", 1)
	e.Lines = []string{"check " + names + " failed before any edit and is outside the approved Intent's scope; no repair round was requested for it"}
	return e
}
