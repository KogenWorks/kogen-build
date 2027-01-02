package build

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// result is `result.json`: the Build's outcome and counts, with extra fields of the outcome.
func (b *Attempt) result(outcome string, extra map[string]any) map[string]any {
	notRun := []string{}
	if b.LastPass != nil {
		notRun = core.NonNil(b.LastPass.NotRun)
	}
	var parent, rootRun any
	if b.Parent != nil {
		parent = *b.Parent
	}
	if b.RootRun != nil {
		rootRun = *b.RootRun
	}
	m := map[string]any{
		"slug":             b.Slug,
		"build":            b.Run.ID,
		"outcome":          outcome,
		"start_head":       b.Start,
		"passes":           b.Pass,
		"not_run":          notRun,
		"reviews":          b.Review,
		"repairs":          b.Repairs,
		"usage":            b.Usage,
		"model_active_ms":  b.ModelActiveMS,
		"unknown_requests": b.UnknownRequests,
		"attempt_usage":    b.AttemptUsage,
		"resumed_from":     parent,
		"root_build":       rootRun,
	}
	if reason := b.noScenarioReason(); reason != "" {
		m["no_scenario_reason"] = reason
	}
	for k, v := range extra {
		m[k] = v
	}
	if b.Executor != nil {
		m["executor"] = b.Executor
	}
	if b.ReviewExecutor != nil {
		m["review_executor"] = b.ReviewExecutor
	}
	if b.StageProgress != nil {
		m["stage_progress"] = b.StageProgress.Value()
	}
	if c := b.comparisonRecord(); c != nil {
		m["check_comparison"] = c
	}
	if proofs := b.oneTimeProofRecords(); len(proofs) > 0 {
		m["one_time_proofs"] = proofs
	}
	return m
}

// stopped reports a Build that ends without a commit on an error (GIT-8, CLI-7) and returns
// the error's exit code.
func (b *Attempt) stopError(e *sys.Error) *sys.Error {
	if e.Class == "provider" && e.Reason == "context_too_long" {
		e = &sys.Error{
			Class: "candidate", Reason: "context_exhausted", Exit: 1, Lines: e.Lines, ProviderFailure: e.ProviderFailure,
			Detail: "the conversation no longer fits " + b.Config.Models["build"].Model + "'s context; edits are left in place",
		}
	}
	return e
}

func (b *Attempt) stopped(e *sys.Error) (int, error) {
	e = b.stopError(e)
	report := b.Phase != "startup"
	if report {
		b.s.Puts(fmt.Sprintf("failed %s: %s (Build %s)", b.Slug, e.Reason, b.Run.ID))
	}
	b.s.Out(e.Render())
	b.reportBaselineStop()
	b.facts.fail(e)
	if err := b.details(e.Reason, report, e.ProviderFailure); err != nil {
		return 70, err
	}
	return e.Exit, nil
}

// interrupted reports a Build the caller interrupted; the Build leaves its edits in place
// (a commit an interrupt let land is undone by the commit itself).
func (b *Attempt) interrupted(signal string) error {
	b.s.Puts(fmt.Sprintf("stopped %s: interrupted (Build %s)", b.Slug, b.Run.ID))
	b.s.Puts(fmt.Sprintf("candidate/interrupted: Build %s stopped by %s; edits are left in place", b.Run.ID, signal))
	b.reportBaselineStop()
	return b.details("interrupted", true, nil)
}

// details ends the Build's records: the user's index put back, what is still failing and
// what the Build edited, the outcome in the run log, `result.json` and the final
// checkpoint.
func (b *Attempt) details(reason string, report bool, providerFailure map[string]any) error {
	if err := b.repo.RestoreIndex(filepath.Join(b.Run.Dir, "index-at-start")); err != nil {
		return err
	}
	still := []string{}
	var notRun []string
	if p := b.LastPass; p != nil {
		still = append(still, p.Failing...)
		if len(p.Moved) > 0 {
			still = append(still, "verification")
		}
		notRun = p.NotRun
	}
	if r := b.LastReview; r != nil && r.Verdict != "approve" {
		still = append(still, "review")
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return err
	}
	edited, err := b.repo.Changed(b.StartTree, tree)
	if err != nil {
		return err
	}
	if len(b.privateBadNames) > 0 {
		filtered := edited[:0]
		for _, p := range edited {
			if !b.privateBadNames[p] {
				filtered = append(filtered, p)
			}
		}
		edited = filtered
	}
	if report {
		if len(notRun) > 0 {
			b.s.Puts("  " + verify.NotRunNotice(notRun))
		}
		if len(still) > 0 {
			b.s.Puts("  still failing: " + strings.Join(still, ", "))
		}
		for _, line := range b.failingOneTimeProofLines() {
			b.s.Puts(line)
		}
		for _, line := range b.comparisonLines() {
			b.s.Puts(line)
		}
		if len(edited) > 0 {
			b.s.Puts("  edited: " + strings.Join(edited, ", "))
		}
		b.putSpend()
		b.s.Puts("  run log: " + b.Run.LogPath)
	}
	stop := b.terminalStop()
	outcome := map[string]any{"event": "outcome", "outcome": reason, "terminal_stop": stop}
	if providerFailure != nil {
		outcome["provider_failure"] = providerFailure
	}
	if b.baselineStop != nil {
		outcome["stopped_during"] = "baseline"
		outcome["baseline_check"] = b.baselineStop
	}
	b.Run.Event(outcome)
	extra := map[string]any{"edited": core.NonNil(edited), "still_failing": still, "terminal_stop": stop}
	if b.Blocker != nil {
		extra["blocker"] = b.Blocker
	}
	if providerFailure != nil {
		extra["provider_failure"] = providerFailure
	}
	if b.baselineStop != nil {
		extra["stopped_during"] = "baseline"
		extra["baseline_check"] = b.baselineStop
	}
	if err := b.Run.Write("result.json", b.result(reason, extra)); err != nil {
		return err
	}
	if err := b.Save(b.Continuation); err != nil {
		return err
	}
	if err := b.facts.update(b, "", reason); err != nil {
		return err
	}
	phase, _ := b.facts.record["phase"].(string)
	b.s.Puts(fmt.Sprintf("  %s Build %s stopped in %s: %s; candidate: %s; evidence: %s; index: %s/index-at-start",
		b.Slug, b.Run.ID, phase, reason, b.Root, b.Run.Dir, b.Run.Dir))
	if b.Blocker != nil {
		b.s.Puts("  kogen intent recover " + b.Run.ID + " --output <new-external-directory> --project " + shellQuote(b.Root))
		b.s.Puts("  Recovery preserves and clears only implementation; the builder-reported claim is unproven. " +
			"Independently Refine, freshly approve and start a fresh Build; resume cannot override a protected blocker.")
	}
	if b.Continuation.Stage == StageReviewOnly {
		b.s.Puts("  review-only checkpoint kept: kogen intent resume " + b.Run.ID + " --project " + shellQuote(b.Root) +
			" starts one fresh review of this unchanged green candidate")
	}
	if b.Continuation.Stage == StageCommitFailed {
		b.s.Puts("  commit checkpoint kept: kogen intent resume " + b.Run.ID + " --project " + shellQuote(b.Root) +
			" commits this verified and reviewed candidate once the commit environment is fixed")
	}
	b.s.Puts("  kogen intent inspect " + b.Run.ID + " --project " + shellQuote(b.Root))
	return nil
}

// failureReference describes only a check actually recorded on this pass.
func (b *Attempt) failureReference(p *verify.Pass) any {
	if p == nil || p.N <= 0 || p.Tree == "" {
		return nil
	}
	for _, name := range p.Failing {
		if !regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`).MatchString(name) || slices.Contains(p.NotRun, name) {
			continue
		}
		var status any
		if name == "acceptance" && p.Acceptance != nil {
			status = p.Acceptance.Status
		}
		for _, c := range slices.Concat(p.Setup, p.Checks) {
			if c.Name == name {
				status = c.Status
				break
			}
		}
		return map[string]any{"kind": "verification_failure", "run_id": b.Run.ID, "pass": p.N, "tree": p.Tree, "check": name, "status": status}
	}
	return nil
}

func (b *Attempt) terminalStop() map[string]any {
	var phase, reason, repair, checkpoint, owner, evidence any
	if b.facts != nil {
		if p, ok := b.facts.record["phase"].(string); ok {
			switch p {
			case "building":
				phase = "build"
			case "reviewing":
				phase = "review"
			case "verifying":
				phase = "verification"
			case "committing":
				phase = "commit"
			default:
				if p != "" {
					phase = p
				}
			}
		}
		if e := b.facts.failure; e != nil {
			reason = map[string]any{"category": e.Class, "kind": e.Reason}
		}
	}
	if b.Continuation.Stage != "" {
		checkpoint = map[string]any{"run_id": b.Run.ID, "stage": b.Continuation.Stage}
		switch b.Continuation.Stage {
		case StageBuilder, StageBuilderVerify, StageUsageLimit:
			owner = "build"
		case StageReview, StageReviewVerify, StageReviewRetry, StageReviewOnly:
			owner = "review"
		}
	}
	if e := b.facts.failure; e != nil && e.Class == "candidate" {
		switch {
		case e.Reason == "review_invalid" && b.Continuation.Stage == StageReviewOnly:
			phase = "review"
			repair = map[string]any{"disposition": "handed_off", "reason": "no_valid_verdict"}
			owner = "review"
		case e.Reason == "review_blocked" && b.Continuation.Stage == StageReviewVerify && b.reviewDecision == "repair_limit_reached":
			phase = "verification"
			repair = map[string]any{"disposition": "handed_off", "reason": "repair_limit_reached"}
			owner = "review"
			evidence = b.reviewEvidence
		case e.Reason == "review_blocked" && b.Continuation.Stage == StageReviewVerify && b.reviewDecision == "valid_blocking_verdict":
			phase = "review"
			repair = map[string]any{"disposition": "handed_off", "reason": "valid_blocking_verdict"}
			owner = "review"
			evidence = b.reviewReceipt
		}
	}
	return map[string]any{"phase": phase, "reason": reason, "repair": repair, "resume_checkpoint": checkpoint, "next_owner": owner, "evidence": evidence}
}
