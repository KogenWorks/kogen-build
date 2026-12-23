package build

import (
	"bytes"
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
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// An independent review that ends without a valid verdict must not strand a green candidate
// that nothing is wrong with, and it must not throw away the reviewer's own repair. For the
// exact verified tree there are up to three automatic fresh reviews (each a new conversation of
// the same kind with the same material and rules, numbered as the next review), and after that
// allowance is spent an explicit `kogen intent resume` of the review-only checkpoint starts one
// more fresh review per resume. Neither reuses the invalid conversation, replays the builder, or
// reruns completed verification of an unchanged tree. A substantive blocker is a valid verdict
// and never goes through here. Any ending without a valid verdict qualifies, whatever its reason,
// native or external reviewer. The green candidate is the base of the review session: the
// complete green pass it was started from, which stays the same through the session's repairs.
// A reviewer that edited the checkout without committing keeps its exact candidate: the retained
// modifications, additions, deletions and modes are bound to the reviewer's own last trusted
// review boundary, never restored to the previous green tree. A retained tree that differs from
// the saved green pass goes through ordinary Verify before a fresh review judges it; a tree that
// is not the reviewer's own (a missing or ambiguous owner, or unrelated drift) refuses the retry
// or resume with the custody diagnostic and is left untouched.

// invalidBase is the green pass the review session was started from. A session that has not
// repaired still works from the pass it was given; a repaired one without a recorded base has
// none.
func invalidBase(inv *invalidReview) *verify.Pass {
	if inv.Base == nil && !inv.Repaired {
		pass := inv.Pass
		return &pass
	}
	return inv.Base
}

// takeInvalid is the fact of the review that just ended invalid, or nil when err is anything
// else.
func (b *Attempt) takeInvalid(err error) *invalidReview {
	inv := b.invalid
	b.invalid = nil
	if e, ok := sys.AsError(err); !ok || e.Class != "candidate" || e.Reason != "review_invalid" {
		return nil
	}
	return inv
}

// reviewWithRetry runs first, the Build's ordinary review (or the resume of a saved one), and
// handles a review that ended without a valid verdict. At a safe boundary of a green candidate
// (the base of the review) the review-only checkpoint is saved, binding the exact retained
// candidate; if fewer than three invalid reviews of this green tree are already recorded and the
// review had not repaired, the invalid review is recorded first and a fresh review follows at
// once, of the retained tree after ordinary Verify when it differs from the saved green pass. Any
// other ending, and an invalid review at an unsafe boundary, is returned unchanged; an
// interrupted non-repaired review keeps its retained candidate at the review-only checkpoint.
func (b *Attempt) reviewWithRetry(ctx context.Context, first func() (Approved, error)) (Approved, error) {
	run := first
	// The green base of the review session stays the complete pass it started from through the
	// session's repairs and across an explicit resume (a resumed session reloads it from the
	// checkpoint). The retained candidate is bound and verified separately, so a repair resets
	// neither the per-tree allowance nor the review numbering.
	sessionBase := b.Continuation.Base
	for {
		b.invalid = nil
		b.reviewSeen = ""
		snap, serr := b.saveRoundIndex()
		if serr != nil {
			return Approved{}, serr
		}
		approved, err := run()
		rerr := b.restoreRoundIndex(snap)
		_ = os.Remove(snap)
		if rerr != nil {
			return Approved{}, errors.Join(err, rerr)
		}
		if err == nil {
			return approved, nil
		}
		inv := b.takeInvalid(err)
		if inv == nil {
			// Preserve interrupted requests, but never turn a substantive verdict into a retry.
			var interrupted *sys.Interrupted
			e, typed := sys.AsError(err)
			if errors.As(err, &interrupted) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || (typed && (e.Class == "provider" || e.Reason == "context_budget_exceeded")) {
				if perr := b.preserveInterruptedReview(); perr != nil {
					return Approved{}, perr
				}
			}
			return Approved{}, err
		}
		inv.Base = invalidBase(inv)
		if sessionBase != nil {
			inv.Base = sessionBase
		} else {
			sessionBase = inv.Base
		}
		automatic := ctx.Err() == nil && b.s.Err() == nil && inv.Base != nil && !inv.Repaired &&
			(b.ReviewRetry == nil || b.ReviewRetry.Tree != inv.Base.Tree || len(b.ReviewRetry.Invalid) < 3)
		why, retained := b.reviewOnlyBlocked(inv)
		if why != "" {
			b.Run.Event(map[string]any{"event": "review_only", "review": inv.Review, "eligible": false, "why": why})
			b.forcedReviewDiagnostic(inv, false)
			return Approved{}, err
		}
		pass := *inv.Base
		rr := b.reviewRetryOf(pass.Tree)
		next := "stop"
		if automatic {
			rr.Automatic, next = true, "automatic"
		}
		rr.Invalid = append(rr.Invalid, InvalidReview{
			Review: inv.Review, Reason: inv.Reason, RejectedVerdict: inv.RejectedVerdict, NoToolReminder: inv.NoToolReminder,
			Run: b.Run.ID, Next: next,
		})
		b.SetPhase(phaseReview)
		if err := b.Save(Continuation{Stage: StageReviewOnly, Pass: &pass, Base: &pass}); err != nil {
			return Approved{}, err
		}
		b.Run.Event(map[string]any{
			"event": "review_only", "review": inv.Review, "eligible": true, "tree": pass.Tree, "next": next,
			"rejected_verdicts": inv.RejectedVerdict, "no_tool_reminders": inv.NoToolReminder,
		})
		if !automatic {
			b.forcedReviewDiagnostic(inv, true)
			return Approved{}, err
		}
		reviewPass, verr := b.verifyRetainedRepair(ctx, pass, retained)
		if verr != nil {
			return Approved{}, verr
		}
		// The verified retained tree is reusable green evidence for the next retry of this session.
		b.LastPass = &reviewPass
		b.Run.Event(map[string]any{
			"event": "review_retry", "kind": "automatic", "from_review": inv.Review, "review": inv.Review + 1, "tree": reviewPass.Tree,
		})
		b.s.Progress(fmt.Sprintf("kogen: review %d ended without a valid verdict; keeping its candidate and starting a fresh review of the verified tree", inv.Review))
		run = func() (Approved, error) { return b.deps.reviewer().Review(ctx, b, reviewPass) }
	}
}

// forcedReviewDiagnostic reports the terminal provider fault without changing the retry or stop.
func (b *Attempt) forcedReviewDiagnostic(inv *invalidReview, eligible bool) {
	if inv.ForcedRoute == "" {
		return
	}
	message := fmt.Sprintf("provider ignored forced submit_review on route %s model %s in review %d", inv.ForcedRoute, inv.ForcedModel, inv.Review)
	if eligible {
		message += "; candidate preserved"
	}
	b.s.Puts(message)
}

// reviewRetryOf is the retry record of the green tree: the Build's own while it concerns that
// tree, otherwise a new one (a different tree is a different candidate with its own allowance).
func (b *Attempt) reviewRetryOf(tree string) *ReviewRetry {
	if b.ReviewRetry == nil || b.ReviewRetry.Tree != tree {
		b.ReviewRetry = &ReviewRetry{Tree: tree, Invalid: []InvalidReview{}}
	}
	return b.ReviewRetry
}

// reviewOnlyBlocked says why the review that ended invalid is not a safe boundary for a
// review-only checkpoint of its green candidate ("" when it is), and the exact retained candidate
// tree when it is: the review must have a base, the complete green pass it was started from, with
// every ordinary precondition of the checkout intact (HEAD, index, approval, baseline and
// configuration, custody). The checkout must be the reviewer's own candidate at its last trusted
// review boundary: the observed tree is compared against the tree the review session last saw,
// not against the green base, so the reviewer's retained repair is kept and a mixed
// reviewer/operator delta (or any other drift) is refused with the custody diagnostic and left
// untouched. A committed change moved HEAD and never qualifies.
func (b *Attempt) reviewOnlyBlocked(inv *invalidReview) (string, string) {
	switch {
	case inv.Reopened:
		return "the review reopened a blocked review; only its own new decision clears the blocker", ""
	case inv.Base == nil && inv.Repaired:
		return "the review already had a verdict judged and its verified edits are part of the pass", ""
	case inv.Base == nil || !inv.Base.Green || !stateComplete(&b.State, inv.Base, b.model):
		return "the verified pass is not complete green evidence", ""
	}
	// Higher-priority causes first: a moved HEAD, a changed approval, baseline or index is
	// reported as itself, never as drift of the candidate's contents.
	for _, check := range []func() error{b.headIntact, b.BaselineIntact, b.approvalIntact, b.indexIntact} {
		if err := check(); err != nil {
			return err.Error(), ""
		}
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return "the candidate tree cannot be read: " + err.Error(), ""
	}
	owned := inv.Base.Tree
	if b.reviewSeen != "" {
		owned = b.reviewSeen
	}
	if tree != owned {
		paths, err := b.observedChanges(owned, tree)
		if err != nil {
			return "candidate contents/modes or unrelated paths changed: " + err.Error(), ""
		}
		return "candidate contents/modes or unrelated paths changed: " + strings.Join(paths, ", ") + "; " + b.treeDrift(tree, owned), ""
	}
	return "", tree
}

// verifyRetainedRepair returns the green pass a fresh review of the retained candidate must
// judge. An unchanged tree keeps the saved green pass. A retained tree that differs from it is
// sent through ordinary Verify (reusing complete green evidence of that exact tree when the
// checkpoint already holds it); a red or interrupted Verify, or one that observes other contents,
// leaves the retained candidate uncommitted and starts no fresh review.
func (b *Attempt) verifyRetainedRepair(ctx context.Context, base verify.Pass, retained string) (verify.Pass, error) {
	if retained == base.Tree {
		return base, nil
	}
	if p := b.LastPass; p != nil && p.Green && p.Tree == retained && stateComplete(&b.State, p, b.model) {
		return *p, nil
	}
	pass, err := b.Verify(ctx)
	if err != nil {
		return verify.Pass{}, err
	}
	if pass.Tree != retained || !pass.Clean || len(pass.Moved) != 0 {
		return verify.Pass{}, sys.Fail("candidate", "review_repair_unverified",
			"verification observed a different candidate than the retained review repair", 1)
	}
	if !pass.Green {
		return verify.Pass{}, sys.Fail("candidate", "review_repair_unverified",
			"the retained review repair did not pass verification and is left uncommitted: "+strings.Join(pass.Failing, ", "), 1)
	}
	return pass, nil
}

// preserveInterruptedReview keeps a review's retained candidate at the review-only
// checkpoint when execution ends at a safe review boundary (an interruption, context error or
// provider ending): the exact reviewer-owned tree is bound separately from its previous green
// pass, so an explicit native resume verifies and reviews it without a further automatic request.
// It changes nothing when there is no retained repair or the boundary is unsafe.
func (b *Attempt) preserveInterruptedReview() error {
	c := b.Continuation
	sess, err := review.DecodeSession(c.Review)
	if err != nil || sess.Reopened {
		return nil
	}
	base := c.Base
	if base == nil && !sess.Repaired {
		base = c.Pass
	}
	if base == nil || !base.Green || !stateComplete(&b.State, base, b.model) {
		return nil
	}
	retained := b.reviewSeen
	if retained == "" {
		retained = sess.Seen
	}
	if retained == "" || retained == base.Tree {
		return nil
	}
	// Compare against the session's trusted tree, not a snapshot taken after the error.
	b.reviewSeen = retained
	why, _ := b.reviewOnlyBlocked(&invalidReview{Base: base})
	if why != "" {
		b.Run.Event(map[string]any{"event": "review_only", "review": b.Review, "eligible": false, "why": why})
		return core.ResumeRefused(why)
	}
	b.reviewRetryOf(base.Tree)
	b.SetPhase(phaseReview)
	if err := b.Save(Continuation{Stage: StageReviewOnly, Pass: base, Base: base}); err != nil {
		return err
	}
	b.Run.Event(map[string]any{"event": "review_only", "review": b.Review, "eligible": true, "tree": base.Tree, "next": "stop"})
	return nil
}

// treeDrift states, from observation, how the candidate tree differs from the green tree of
// its pass: both identities and the changed paths, or the concrete reason the paths cannot be
// listed.
func (b *Attempt) treeDrift(observed, green string) string {
	fact := fmt.Sprintf("observed tree %s, green tree %s", short(observed), short(green))
	paths, err := b.observedChanges(green, observed)
	if err != nil {
		return fact + "; the changed paths cannot be inspected: " + err.Error()
	}
	if len(paths) == 0 {
		return fact + "; no path differs in the compared trees"
	}
	return fact + "; changed paths: " + strings.Join(paths, ", ")
}

// discardReviewEdits puts the checkout back to the green tree of the review's pass: the
// reviewer's uncommitted modifications, deletions and additions go, in that one step, and
// the discarded paths are recorded in the run log. The result must be exactly the green tree.
// It serves only the external review-stage adapter, whose reviewer has no resume capability;
// the native invalid-verdict retry and review-only resume keep the reviewer's candidate instead.
func (b *Attempt) discardReviewEdits(inv *invalidReview, current string) ([]string, error) {
	green := inv.Pass.Tree
	paths, err := b.repo.RestoreTree(current, green)
	if err != nil {
		return nil, err
	}
	discarded := make([]map[string]any, 0, len(paths))
	names := make([]string, 0, len(paths))
	for _, p := range paths {
		discarded = append(discarded, map[string]any{"path": p.Path, "change": p.Change})
		names = append(names, p.Path)
	}
	b.Run.Event(map[string]any{
		"event": "review_edits_discarded", "review": inv.Review, "tree": green, "candidate": current, "paths": discarded,
	})
	now, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return names, err
	}
	if now != green {
		return names, fmt.Errorf("the checkout is not the green tree after the restore")
	}
	return names, nil
}

// approvalIntact is the exact approval record the Build started from.
func (b *Attempt) approvalIntact() error {
	current, err := readBounded(project.ApprovalPath(b.Root, b.Slug))
	if err != nil {
		return err
	}
	saved, derr := decodeBase64(b.ApprovalBytes)
	if derr != nil || !bytes.Equal(current, saved) {
		return fmt.Errorf("the approval changed")
	}
	return nil
}

// indexIntact is the user's index as this run found it: the same bytes, or the same staged
// entries after a status refreshed its stat cache.
func (b *Attempt) indexIntact() error {
	current, err := readBounded(b.GitIndex)
	if err != nil {
		return err
	}
	original, err := readBounded(filepath.Join(b.Run.Dir, "index-at-start"))
	if err != nil {
		return err
	}
	if bytes.Equal(current, original) {
		return nil
	}
	format, err := b.repo.ObjectFormat()
	if err != nil || !git.StagedEquivalent(current, original, format) {
		return fmt.Errorf("the staged index changed")
	}
	return nil
}

// saveRoundIndex copies the index as an agent round starts so restoreRoundIndex can put its
// staged entries back when the round ends, however it ends.
func (b *Attempt) saveRoundIndex() (string, error) {
	f, err := os.CreateTemp(b.Run.Dir, "round-index-*")
	if err != nil {
		return "", err
	}
	snap := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(snap)
		return "", err
	}
	if err := b.repo.SaveIndex(snap); err != nil {
		_ = os.Remove(snap)
		return "", err
	}
	return snap, nil
}

// restoreRoundIndex restores the staged entries of the index to snap, leaving working files as
// the agent left them. If HEAD moved and the index carries changes from that commit, it notes
// callerIndexMoved before restoring so the moved-base check still stops as head_moved.
func (b *Attempt) restoreRoundIndex(snap string) error {
	if snap == "" {
		return nil
	}
	current, err := readBounded(b.GitIndex)
	if err != nil {
		return err
	}
	original, err := readBounded(snap)
	if err != nil {
		return err
	}
	if bytes.Equal(current, original) {
		return nil
	}
	format, err := b.repo.ObjectFormat()
	if err == nil && git.StagedEquivalent(current, original, format) {
		return nil
	}
	if head := b.repo.Head(); head != "" && head != b.Start && b.indexMatchesHeadCommit(snap, head) {
		b.callerIndexMoved = true
	}
	return b.repo.RestoreIndex(snap)
}

// releaseRoundIndex restores and removes the active builder round's saved index snapshot.
// It is safe to call more than once.
func (b *Attempt) releaseRoundIndex() error {
	snap := b.roundIndex
	b.roundIndex = ""
	if snap == "" {
		return nil
	}
	defer os.Remove(snap)
	return b.restoreRoundIndex(snap)
}

// indexMatchesHeadCommit reports whether the index changed from snap on a path that b.Start..head
// also changed, with the index holding head's entry for that path. If the index or commit cannot
// be inspected, it reports true so a caller commit is not silently rebased over.
func (b *Attempt) indexMatchesHeadCommit(snap, head string) bool {
	origTree, err := b.indexTree(snap)
	if err != nil {
		return true
	}
	currTree, err := b.indexTree(b.GitIndex)
	if err != nil {
		return true
	}
	headChanges, err := b.repo.Changed(b.Start, head)
	if err != nil {
		return true
	}
	indexChanges, err := b.repo.Changed(origTree, currTree)
	if err != nil {
		return true
	}
	for _, p := range indexChanges {
		if !slices.Contains(headChanges, p) {
			continue
		}
		staged, err1 := b.repo.OK("ls-tree", currTree, "--", p)
		inHead, err2 := b.repo.OK("ls-tree", head, "--", p)
		if err1 != nil || err2 != nil || staged == inHead {
			return true
		}
	}
	return false
}

// reviewOnlyRefusal is why the review-only checkpoint cannot start its fresh review ("" when it
// can): the saved pass must be complete green evidence and its tree the one the checkpoint's
// retry record concerns. The checkout is the checkpoint's retained candidate, which may differ
// from that green tree by the stopped reviewer's repair; the resume verifies it before reviewing.
func (b *Attempt) reviewOnlyRefusal() (string, error) {
	pass := b.Continuation.Pass
	if pass != nil && pass.Green && stateComplete(&b.State, pass, b.model) && b.ReviewRetry != nil && b.ReviewRetry.Tree == pass.Tree {
		return "", nil
	}
	tree, err := snapshotTreeEnv(b.repo, b.Start, b.Excluded, b.observationEnv)
	if err != nil {
		return "", err
	}
	green := ""
	if pass != nil {
		green = pass.Tree
	}
	return "the candidate is not the green tree of the saved review-only pass: " + b.treeDrift(tree, green), nil
}

// reviewOnlyFresh prepares the explicit resume of a review-only checkpoint: after the ordinary
// custody checks of Resume (and a saved pass that is the green tree of the retry record), the
// retained candidate is verified through ordinary Verify when it differs from that green pass;
// the routing then starts one fresh review of the verified retained tree, with no builder round
// and no Shape or Build replay. An unchanged tree with complete reusable green evidence follows
// the unedited path. A fresh review of this tree is recorded as started; whether another follows
// is decided by the number of invalid reviews recorded for the tree.
func (b *Attempt) reviewOnlyFresh(ctx context.Context) (verify.Pass, error) {
	c := b.Continuation
	pass := *c.Pass
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return verify.Pass{}, err
	}
	reviewPass, err := b.verifyRetainedRepair(ctx, pass, tree)
	if err != nil {
		return verify.Pass{}, err
	}
	// The fresh review judges the verified retained tree, as an ordinary Build's review follows
	// its green pass; an unchanged tree keeps the saved green pass.
	b.LastPass = &reviewPass
	if err := b.Track(); err != nil {
		return verify.Pass{}, err
	}
	rr := b.reviewRetryOf(pass.Tree)
	rr.Automatic = true
	var invalid []map[string]any
	for _, i := range rr.Invalid {
		invalid = append(invalid, map[string]any{
			"review": i.Review, "reason": i.Reason, "rejected_verdicts": i.RejectedVerdict, "no_tool_reminders": i.NoToolReminder, "run": i.Run,
		})
	}
	from := 0
	if n := len(rr.Invalid); n > 0 {
		from = rr.Invalid[n-1].Review
	}
	b.Run.Event(map[string]any{
		"event": "review_retry", "kind": "resume", "from_review": from, "review": b.Review + 1, "tree": reviewPass.Tree,
		"parent": nonNilString(b.Parent), "invalid_reviews": core.NonNil(invalid),
	})
	if err := b.Save(c); err != nil {
		return verify.Pass{}, err
	}
	return reviewPass, nil
}

func nonNilString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// ---- resume of an external review stage ----

// An external reviewer's session has resume capability none, so resuming a review stage of one
// never continues it: it starts one fresh review of the green pass that session was started
// from (Continuation.Base), discarding the stopped session's uncommitted edits first. Work
// only a blocker's own reviewer can clear, and checkpoints that record no complete green base,
// are refused before anything is changed.

// externalReviewStage is whether the checkpoint is a review stage of an external reviewer.
func (b *Attempt) externalReviewStage() bool {
	return b.Config != nil && b.Config.Models["review"].External() &&
		slices.Contains([]string{StageReview, StageReviewVerify, StageReviewRetry}, b.Continuation.Stage)
}

// externalReviewRefusal is why the external review stage of the checkpoint cannot be resumed
// ("" when a fresh review can start, and for every other checkpoint).
func (b *Attempt) externalReviewRefusal() string {
	if !b.externalReviewStage() {
		return ""
	}
	c, x := b.Continuation, b.Config.Models["review"].Executor
	who := fmt.Sprintf("review %d by executor %s", b.Review, x)
	blocked := c.Stage == StageReviewRetry
	if c.Stage == StageReviewVerify {
		sess, err := review.DecodeSession(c.Review)
		if err != nil {
			return who + " cannot be continued (resume capability: none) and its saved state cannot be read"
		}
		blocked = sess.Verdict != nil && sess.Verdict.Verdict == "changes"
	}
	if blocked {
		return who + " ended with a blocking finding that only that reviewer's own new decision can clear, and its session cannot be resumed (resume capability: none); " +
			"inspect the preserved candidate and evidence read-only and preserve them manually, then start a fresh Build from a Build-clean checkout " +
			"under the still-current exact approval (ordinary Refine and new approval if the authority must change)"
	}
	if base := c.Base; base == nil || !base.Valid() || !base.Green || !stateComplete(&b.State, base, b.model) {
		return who + " cannot be continued (resume capability: none) and this checkpoint records no complete green pass that review started from, " +
			"so no fresh review can start from verified work; start a fresh Build from a Build-clean checkout under the still-current exact approval"
	}
	return ""
}

// externalReviewFresh prepares the one fresh review of the saved green base, with no builder
// round and no verification rerun; the routing commits what that review approves.
func (b *Attempt) externalReviewFresh() (verify.Pass, error) {
	base := *b.Continuation.Base
	n, x := b.Review, b.Config.Models["review"].Executor
	b.s.Puts(fmt.Sprintf("review %d by executor %s cannot be continued (resume capability: none); starting fresh review %d of the green candidate verified in pass %d, with no builder round and no rerun of its checks",
		n, x, n+1, base.N))
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return verify.Pass{}, err
	}
	if tree != base.Tree {
		paths, err := b.discardReviewEdits(&invalidReview{Review: n, Pass: base}, tree)
		if err != nil {
			return verify.Pass{}, core.ResumeRefused("review " + fmt.Sprint(n) + "'s uncommitted edits could not be discarded: " + err.Error())
		}
		b.s.Puts(fmt.Sprintf("discarded review %d's uncommitted edits, which are not part of that green candidate: %s", n, strings.Join(paths, ", ")))
	}
	// The fresh review judges the base, as an ordinary Build's review follows its green pass.
	b.LastPass = &base
	if err := b.Track(); err != nil {
		return verify.Pass{}, err
	}
	return base, nil
}
