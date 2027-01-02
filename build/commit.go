package build

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/sys"
)

// commitApproved is the verified commit (GIT-3..8) of what review approved; on a commit it
// reports the landing. When the candidate is no longer the reviewed tree it commits nothing and
// reports drifted (the routing starts verification and review over); with restart false that
// stops the Build instead: the resume of a failed commit never runs a new cycle.
func (b *Attempt) commitApproved(ctx context.Context, ap Approved, restart bool) (drifted bool, err error) {
	b.s.Progress(b.phaseProgress("kogen: committing"))
	if err := b.s.Err(); err != nil {
		return false, err
	}
	// No route commits while a screen Build still owes the run on its start commit.
	if err := b.runStartAcceptance(ctx); err != nil {
		return false, err
	}
	if err := b.BaselineIntact(); err != nil {
		return false, err
	}
	if err := b.provenBaseMoved(); err != nil {
		return false, err
	}
	if err := b.headIntact(); err != nil {
		return false, err
	}
	pass, review := ap.Pass, ap.Review
	if err := b.requireScenarios(pass); err != nil {
		return false, err
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return false, err
	}
	if err := b.provenUnchanged(tree); err != nil {
		return false, err
	}
	if !(pass.Green && pass.Clean && review.Tree == pass.Tree) || tree != pass.Tree {
		if !restart {
			return false, core.ResumeRefused("the candidate is no longer the reviewed tree " + pass.Tree + "; " + b.treeDrift(tree, pass.Tree))
		}
		// Something changed after the reviewed pass: verify and review again.
		return true, nil
	}
	if err := b.historyIntact(tree); err != nil {
		return false, err
	}
	if err := b.checkLandingProtectedEdits(tree); err != nil {
		return false, err
	}
	_, retired, owners, err := b.historicalChanges(tree)
	if err != nil {
		return false, err
	}
	headTree, err := b.repo.Resolve(b.Start + "^{tree}")
	if err != nil {
		return false, err
	}
	commitTree, err := treeWithoutIntentDir(b.repo, pass.Tree, b.Slug)
	if err != nil {
		return false, err
	}
	alreadyPresent := commitTree == headTree
	commit := b.Start
	if !alreadyPresent {
		if err := b.checkReplayEvidence(ctx, pass.Tree); err != nil {
			return false, err
		}
		if err := b.checkPrivateInfo(pass.Tree); err != nil {
			return false, err
		}
		if err := b.Save(Continuation{Stage: StageCommit, Tree: pass.Tree}); err != nil {
			return false, err
		}
		if err := b.facts.update(b, "committing", ""); err != nil {
			return false, err
		}
		b.Run.Event(map[string]any{"event": "commit", "tree": commitTree})
		commit, err = b.repo.Commit(b.s, git.CommitSpec{
			Tree: commitTree, Start: b.Start, Title: b.intent.Title, Slug: b.Slug,
			MessageFile: filepath.Join(b.Run.Dir, "commit-message.txt"),
		})
		if err != nil {
			// A definite failure with HEAD still at the start leaves the verified candidate intact
			// and resumable; an interrupt, a crash or a hook-undone commit stays an uncertain
			// commit boundary.
			var failure *sys.Error
			if errors.As(err, &failure) && failure.Class == "environment" && failure.Reason == "commit_failed" && b.repo.Head() == b.Start {
				b.Continuation = Continuation{Stage: StageCommitFailed, Tree: pass.Tree}
			}
			return false, err
		}
	}
	if commitTree != pass.Tree {
		b.recordPassedForTree(commitTree, pass.Checks)
		b.recordLandedKeys(commitTree, pass.Checks)
	}
	approvalPath := project.ApprovalPath(b.Root, b.Slug)
	var removalFailure error
	if err := os.Remove(approvalPath); err != nil && !os.IsNotExist(err) {
		removalFailure = err
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			removalFailure = pathErr.Err
		}
	}
	var patchRemovalFailure error
	if b.Proven != nil {
		patchPath := filepath.Join(b.Root, filepath.FromSlash(b.Proven.Patch))
		if err := os.Remove(patchPath); err != nil && !os.IsNotExist(err) {
			patchRemovalFailure = err
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				patchRemovalFailure = pathErr.Err
			}
		}
	}
	b.SetPhase(phaseLanded)
	if err := b.Save(Continuation{Stage: StageLanded, Commit: commit, AlreadyPresent: alreadyPresent}); err != nil {
		return false, err
	}
	if removalFailure != nil {
		b.Run.Event(map[string]any{"event": "approval_removal_failed", "path": approvalPath, "error": removalFailure.Error()})
	}
	if patchRemovalFailure != nil {
		b.Run.Event(map[string]any{"event": "patch_removal_failed", "path": b.Proven.Patch, "error": patchRemovalFailure.Error()})
	}
	var notes []map[string]any
	for _, f := range review.Findings {
		if f["severity"] == "note" {
			notes = append(notes, f)
		}
	}
	outcome := "landed"
	if alreadyPresent {
		outcome = "already_present"
	}
	b.Run.Event(map[string]any{"event": "outcome", "outcome": outcome, "commit": commit})
	if err := b.Run.Write("result.json", b.result(outcome, map[string]any{"commit": commit})); err != nil {
		return false, err
	}
	if err := b.facts.update(b, "", outcome); err != nil {
		return false, err
	}
	if alreadyPresent {
		b.s.Puts(fmt.Sprintf("already present %s at HEAD %s (Build %s)", b.Slug, commit, b.Run.ID))
	} else {
		b.s.Puts(fmt.Sprintf("landed %s %s (Build %s)", b.Slug, short(commit), b.Run.ID))
		builder := roleIdentity(b.Config.Models["build"])
		if b.Proven != nil {
			builder = "none, proven patch " + b.Proven.Patch
		}
		b.s.Puts("  build model: " + builder)
		b.s.Puts("  review model: " + roleIdentity(b.Config.Models["review"]))
	}
	for _, p := range retired {
		b.s.Puts("  retired " + owners[p] + ": " + p)
	}
	b.s.Puts("  checks: " + pass.ChecksLine())
	if line := b.scenarioProofLine(); line != "" {
		b.s.Puts(line)
	}
	if reason := b.noScenarioReason(); reason != "" {
		b.s.Puts("  no scenario: no observable change: " + reason)
	}
	for _, line := range b.comparisonLines() {
		b.s.Puts(line)
	}
	line := "  review: approved"
	if len(notes) > 0 {
		line += fmt.Sprintf(", %d note(s)", len(notes))
	}
	b.s.Puts(line)
	for _, f := range notes {
		b.s.Puts(fmt.Sprintf("  note: %s:%s: %s", core.Display(f["path"]), core.Display(f["line"]), core.Display(f["message"])))
	}
	if removalFailure != nil {
		b.s.Puts(fmt.Sprintf("  note: could not remove the approval file %s: %s", approvalPath, removalFailure))
	}
	if patchRemovalFailure != nil {
		b.s.Puts(fmt.Sprintf("  note: could not remove the patch file %s: %s", b.Proven.Patch, patchRemovalFailure))
	}
	if line := b.reviewRepairedLine(pass.Tree); line != "" {
		b.s.Puts(line)
	}
	if line := b.sharedSupportLine(pass.Tree); line != "" {
		b.s.Puts(line)
	}
	b.putSpend()
	return false, nil
}

// roleIdentity names one effective configured role in the landed summary: its provider or
// external executor, model and effort only, never its endpoint or credentials.
func roleIdentity(r project.Role) string {
	if r.External() {
		return "external " + r.Executor + "/" + r.Model + " (" + r.Effort + ")"
	}
	return r.Provider + "/" + r.Model + " (" + r.Effort + ")"
}

// maxRepairedPaths is how many repaired paths the landed summary names.
const maxRepairedPaths = 5

// reviewRepairedLine names the paths the review changed between the tree it started on and the
// committed tree, or is empty when it changed nothing or the comparison is not possible.
func (b *Attempt) reviewRepairedLine(committed string) string {
	if b.ReviewStart == "" || committed == "" {
		return ""
	}
	paths, err := b.repo.Changed(b.ReviewStart, committed)
	if err != nil || len(paths) == 0 {
		return ""
	}
	paths = slices.Sorted(slices.Values(paths))
	line := "  review repaired: "
	if len(paths) > maxRepairedPaths {
		return line + strings.Join(paths[:maxRepairedPaths], ", ") + fmt.Sprintf(", and %d more", len(paths)-maxRepairedPaths)
	}
	return line + strings.Join(paths, ", ")
}

// putSpend writes what the Build spent: the repairs line, then the executor lines. The
// repairs line leaves out a native token total of exactly "0" when an executor line follows,
// since that total does not count the executor's own usage.
func (b *Attempt) putSpend() {
	var executors []string
	if x := b.Executor; x != nil && x.Name != executor.Native {
		executors = append(executors, "  executor: "+x.Name+" ("+executorUsageLine(x.Usage)+")")
	}
	if x := b.ReviewExecutor; x != nil {
		executors = append(executors, "  review executor: "+x.Name+" ("+executorUsageLine(x.Usage)+")")
	}
	parts := []string{fmt.Sprintf("repairs: %d", b.Repairs)}
	if tokens := b.Usage.Total(); tokens != "0" || len(executors) == 0 {
		parts = append(parts, "tokens: "+tokens)
	}
	parts = append(parts, "time: "+duration(b.elapsed()))
	b.s.Puts("  " + strings.Join(parts, " · "))
	for _, line := range executors {
		b.s.Puts(line)
	}
}

func duration(d interface{ Seconds() float64 }) string {
	s := int(d.Seconds())
	switch {
	case s >= 3600:
		return fmt.Sprintf("%dh%02dm%02ds", s/3600, s/60%60, s%60)
	case s >= 60:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", s)
}
