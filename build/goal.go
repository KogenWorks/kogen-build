package build

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/loop"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

func (b *Attempt) runGoal(ctx context.Context, base []any) ([]string, error) {
	if err := b.Save(Continuation{Stage: StageBuilderVerify, Input: base}); err != nil {
		return nil, err
	}
	staged := b.StageProgress != nil && b.StageProgress.Phase == phaseStage
	last := b.goalPass
	if staged {
		last = nil
		if red := b.noEdit.red; red != nil {
			last = &red.pass
		}
	}
	if last != nil {
		tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
		if err != nil {
			return nil, err
		}
		if tree == last.Tree {
			repeating := b.noEdit.answeredWithoutToolUse && b.repeatSetupAfterUneditedAnswer(*last)
			if !repeating && !staged && !hostFailed(*last) {
				b.LastPass = last
				return b.goalList(*last)
			}
		}
	}
	failed, err := b.repairedSetup(ctx)
	if err != nil {
		return nil, err
	}
	if failed != nil {
		return b.repairList(*failed)
	}
	if err := verify.Fix(ctx, b.s, b.verifyInput(b.Pass)); err != nil {
		return nil, err
	}
	if staged {
		feedback, landed, err := b.stageGate(ctx)
		if err != nil {
			return nil, err
		}
		b.goalLanded = landed
		if landed {
			return nil, nil
		}
		return []string{feedback}, nil
	}
	pass, err := b.Verify(ctx)
	if err != nil {
		return nil, err
	}
	return b.repairList(pass)
}

func (b *Attempt) repairList(pass verify.Pass) ([]string, error) {
	b.goalPass = &pass
	list, err := b.goalList(pass)
	if len(list) != 0 && !hostFailed(pass) {
		b.Repairs++
	}
	return list, err
}

func (b *Attempt) goalList(pass verify.Pass) ([]string, error) {
	if err := b.repeatedSetupStop(pass); err != nil {
		return nil, err
	}
	if err := b.hostOrBaseStop(pass); err != nil {
		return nil, err
	}
	list := b.unmet(pass)
	b.greenGoal = nil
	if len(list) == 0 {
		b.greenGoal = &pass
	}
	b.Run.Event(map[string]any{"event": "goal_pass", "pass": pass.N, "tree": pass.Tree, "unmet": core.NonNil(list)})
	if len(list) == 0 {
		if err := b.preFailingStop(pass); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func goalFailures(pass verify.Pass) []string {
	if !pass.Clean || len(pass.Moved) != 0 {
		item := "Verification changed the worktree. Restore a stable tree and run all checks again."
		if len(pass.Moved) != 0 {
			item += " files changed while checks ran: " + strings.Join(pass.Moved, ", ")
		}
		return []string{item}
	}
	if pass.Green && len(pass.NotRun) == 0 && len(pass.Failing) == 0 && !slices.ContainsFunc(slices.Concat(pass.Setup, pass.Checks), func(c verify.CommandResult) bool { return c.Status != 0 }) {
		return nil
	}
	list := problemItems(pass)
	for _, check := range pass.NotRun {
		list = append(list, "check not run: "+check+" (not run because an earlier item failed)")
	}
	for _, c := range pass.Setup {
		if c.Status != 0 {
			list = append(list, "failed setup "+c.Name+" ("+c.Command+"), exit status "+strconv.Itoa(c.Status)+":\n"+tools.Cut(mask(verify.Tail(c.Output, 60))))
		}
	}
	for _, c := range pass.Checks {
		if c.Status != 0 {
			list = append(list, "failed check "+c.Name+" ("+c.Command+"):\n"+tools.Cut(mask(verify.Tail(c.Output, 60))))
		}
	}
	if len(list) == 0 {
		list = slices.Clone(pass.Failing)
	}
	if len(list) == 0 {
		list = []string{"verification is not green"}
	}
	return list
}

var mask = (*verify.Redactor)(nil).Redact

func hostFailed(pass verify.Pass) bool {
	return slices.ContainsFunc(pass.Checks, func(r verify.CommandResult) bool {
		if isSyntheticCheck(r.Name) {
			return false
		}
		_, ok := verify.EnvFailure(r)
		return ok
	})
}

func problemItems(pass verify.Pass) []string {
	var list []string
	add := func(prefix string, problems []string) {
		for _, p := range problems {
			list = append(list, prefix+tools.Cut(mask(p)))
		}
	}
	if a := pass.Acceptance; a != nil && len(a.Problems) > 0 {
		add("", a.Problems)
	} else {
		list = missingAcceptanceItems(pass)
	}
	if pass.Model.Failed() {
		add("model: ", pass.Model.Problems)
	}
	for _, m := range pass.MaintainedModels {
		if m.Result.Failed() {
			add("model "+m.Path+": ", m.Result.Problems)
		}
	}
	for _, f := range pass.MaintainedFeatures {
		if f.Result != nil {
			add("feature "+f.Path+": ", f.Result.Problems)
		}
	}
	return list
}

func (b *Attempt) diffSoFar() string {
	tree, err := snapshotTree(b.checkRepo(), b.Start, b.Excluded)
	if err != nil {
		return "(diff unavailable: " + err.Error() + ")"
	}
	diff, err := b.repo.OK("diff", "--no-color", b.Start, tree)
	if err != nil {
		return "(diff unavailable: " + err.Error() + ")"
	}
	const limit = 48 << 10
	if len(diff) > limit {
		stat, _ := b.repo.OK("diff", "--no-color", "--stat", b.Start, tree)
		diff = diff[:limit] + "\n... diff cut; the files are in the working tree. Changed files:\n" + stat
	}
	return diff
}

func (b *Attempt) goalLoop(rd loop.Round, role project.Role, hooks loop.Hooks, base func() []any) (*loop.GoalLoop, error) {
	brief, err := b.brief()
	if err != nil {
		return nil, err
	}
	goalIntent := brief.Stable
	if brief.Dynamic != "" {
		goalIntent += "\n\n" + brief.Dynamic
	}
	g := &loop.GoalLoop{
		Round:     rd,
		Requester: attemptRequester{b, role},
		Hooks:     hooks,
		Goal: func(ctx context.Context) ([]string, error) {
			started, passBefore, n := b.recRoundStart, b.Pass, b.recRounds+1
			b.roundDone = func() {
				b.recordRound(n, started, passBefore, b.recFeedback)
				b.recRounds, b.recFeedback, b.recRoundStart = n, "", time.Now()
			}
			list, err := b.runGoal(ctx, base())
			b.finishRound()
			return list, err
		},
		Tree: func(ctx context.Context) (string, error) {
			return snapshotTree(b.checkRepo(), b.Start, b.Excluded)
		},
		Diff: func(ctx context.Context) (string, error) {
			return b.diffSoFar(), nil
		},
		Intent: goalIntent,
	}
	return g, nil
}

func (b *Attempt) goalEnd(res loop.GoalResult) error {
	b.Run.Event(map[string]any{"event": "goal_result", "outcome": string(res.Outcome), "turns": res.Turns, "conversations": res.Conversations, "unmet": core.NonNil(res.Unmet)})
	switch res.Outcome {
	case loop.GoalUnchanged:
		e := sys.Fail("candidate", "no_progress", "the goal remains unmet after repeated actions, messages or edits without progress; edits are left in place", 1)
		e.Lines = []string{"unmet: " + strings.Join(res.Unmet, "; ")}
		return e
	}
	return nil
}
