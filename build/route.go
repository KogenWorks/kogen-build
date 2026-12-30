package build

import (
	"context"
	"fmt"

	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// The outer routing of the candidate (verify → review → repair → commit, and the resume of a
// Build stopped at one of those steps) is kogen-coordinator's route. The Build keeps its
// implementation loop and feedback policy; steps are its phases as the routing drives them.

// steps is the Build's phases through route's narrow interface: the evidence is a verification
// pass, the approval what a review approved.
type steps struct{ b *Attempt }

var _ route.Steps[verify.Pass, Approved] = steps{}

// Verify is the whole-Intent pass. A builder pass (after a builder round) is also checked for a
// repeated host or base failure; a pass that only restarts verification after a drifted review
// is not. That restart does not run at all when the candidate tree is still the tree of the last green,
// clean pass: it returns that pass and logs verify_skipped. A red pass goes back to the builder as its feedback, with the unmoved-failing-set notice when it applies.
// After a builder round, the affected commands of the checks (project.Check.Affected) run first when the Build
// has no declared stages: a red affected pass is that feedback and the whole gate does not run; a green one is
// followed by the whole gate, which stays mandatory before review and commit.
// A green builder pass with a kept capture of an approved picture goes back to the builder for the comparison
// before review (design_comparison.go); a round that leaves that tree as it was gets the same pass, and
// nothing runs again.
func (s steps) Verify(ctx context.Context, builderPass bool) (verify.Pass, bool, string, error) {
	b := s.b
	// Only the builder round that follows a comparison request answers it.
	asked := b.design
	b.design = nil
	if b.repo.Head() != "" && b.repo.Head() != b.Start {
		if err := b.rebaseActive(); err != nil {
			return verify.Pass{}, false, "", err
		}
		builderPass = false
	}
	if builderPass && asked != nil {
		if pass, feedback, answered, err := b.answerComparison(asked); err != nil || answered {
			return pass, err == nil && feedback == "", feedback, err
		}
	}
	if builderPass {
		pass, feedback, red, err := b.affectedFirst(ctx)
		if err != nil {
			return verify.Pass{}, false, "", err
		}
		if b.repo.Head() != "" && b.repo.Head() != b.Start {
			return s.Verify(ctx, false)
		}
		if red {
			return pass, false, feedback, nil
		}
	}
	if !builderPass {
		if last, ok, err := b.unchangedSinceGreenPass(); err != nil {
			return verify.Pass{}, false, "", err
		} else if ok {
			b.Run.Event(map[string]any{"event": "verify_skipped", "pass": last.N, "tree": last.Tree, "message": "verification after review skipped: the candidate tree is unchanged since the last green verification pass"})
			return last, true, "", nil
		}
	}
	pass, err := b.Verify(ctx)
	if err != nil {
		return verify.Pass{}, false, "", err
	}
	if b.repo.Head() != "" && b.repo.Head() != b.Start {
		return s.Verify(ctx, false)
	}
	if pass.Green && len(b.unmet(pass)) > 0 {
		pass.Green = false
		b.LastPass = &pass
	}
	if builderPass {
		if err := b.hostOrBaseStop(pass); err != nil {
			return verify.Pass{}, false, "", err
		}
	}
	if err := b.preFailingStop(pass); err != nil {
		return verify.Pass{}, false, "", err
	}
	reduced, _ := b.deferPreFailing(pass)
	if b.ext != nil {
		if err := b.externalStalled("", reduced); err != nil {
			return verify.Pass{}, false, "", err
		}
	}
	if err := b.repeatedFailure("", reduced); err != nil {
		return verify.Pass{}, false, "", err
	}
	b.remember("", reduced)
	editedNotice := b.unmovedNotice("", pass)
	if len(b.unmet(pass)) > 0 {
		if b.activeRebase {
			return pass, false, "", sys.Fail("verification", "moved_base_red", "the rebased candidate failed fresh verification and stays uncommitted:\n"+b.PassFeedback(pass, "finish"), 1)
		}
		b.Repairs++
		return pass, false, withNotice(editedNotice, b.PassFeedback(pass, "finish")), nil
	}
	// A screen Build's first green pass: the acceptance runs on the start commit before Review.
	if feedback, slowErr, failed := b.checkSlowdown(ctx, &pass); slowErr != nil {
		return pass, false, "", slowErr
	} else if failed {
		return pass, false, feedback, nil
	}
	if err := b.runStartAcceptance(ctx); err != nil {
		return verify.Pass{}, false, "", err
	}
	if builderPass {
		if feedback := b.askComparison(pass); feedback != "" {
			return pass, false, feedback, nil
		}
	}
	return pass, true, "", nil
}

// unchangedSinceGreenPass returns the remembered last pass when it is green, clean and has a tree
// and the candidate tree (read as the commit reads it) is that tree.
func (b *Attempt) unchangedSinceGreenPass() (verify.Pass, bool, error) {
	last := b.LastPass
	if b.SlowdownStopped || last == nil || !last.Green || !last.Clean || last.Tree == "" || len(goalFailures(*last)) > 0 {
		return verify.Pass{}, false, nil
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return verify.Pass{}, false, err
	}
	if tree != last.Tree {
		return verify.Pass{}, false, nil
	}
	return *last, true, nil
}

// Review is a fresh review of a green pass, with the Build's handling of a review that ends
// without a valid verdict.
func (s steps) Review(ctx context.Context, pass verify.Pass) (Approved, error) {
	b := s.b
	b.ReviewStart = pass.Tree
	approved, err := b.reviewWithRetry(ctx, func() (Approved, error) { return b.deps.reviewer().Review(ctx, b, pass) })
	if err != nil {
		return Approved{}, err
	}
	return approved, b.Track()
}

// Continue continues the review of the checkpoint.
func (s steps) Continue(ctx context.Context) (Approved, error) {
	b := s.b
	return b.reviewWithRetry(ctx, func() (Approved, error) { return b.deps.reviewer().Resume(ctx, b) })
}

// Continuable: only the review stage of an external reviewer cannot be continued.
func (s steps) Continuable() bool { return !s.b.externalReviewStage() }

// Fresh prepares the fresh review of a review-only checkpoint, or of the external review stage.
func (s steps) Fresh(ctx context.Context, stage string) (verify.Pass, error) {
	if stage == StageReviewOnly {
		return s.b.reviewOnlyFresh(ctx)
	}
	return s.b.externalReviewFresh()
}

// Approved is the saved approval of a commit_failed checkpoint.
func (s steps) Approved(context.Context) (Approved, error) {
	b := s.b
	pass, review := *b.LastPass, *b.LastReview
	b.s.Puts(fmt.Sprintf("finishing the commit of the candidate verified in pass %d and approved in review %d, "+
		"with no builder round, no review and no rerun of its checks", pass.N, review.N))
	return Approved{Pass: pass, Review: review}, nil
}

func (s steps) Commit(ctx context.Context, ap Approved, restart bool) (bool, error) {
	if restart && s.b.repo.Head() != s.b.Start && s.b.repo.Head() != "" {
		if err := s.b.rebaseActive(); err != nil {
			return false, err
		}
		return true, nil
	}
	return s.b.commitApproved(ctx, ap, restart)
}
