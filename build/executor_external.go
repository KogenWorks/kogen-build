package build

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
)

// externalBuild is what a Build keeps of an external build executor (docs/executor-contract.md):
// the executor Deps.External gave for the role, its validated descriptor and the round cap.
// A Build with the native builder has none.
type externalBuild struct {
	exec      executor.Executor
	desc      executor.Descriptor
	maxRounds int
}

// selectExecutor is the external executor the build role selects, or nil for the native
// builder. A role that selects one the program cannot provide stops with executor/unavailable
// before any run exists; an executor whose descriptor does not fit the contract does too.
func selectExecutor(d Deps, role project.Role) (*externalBuild, error) {
	if !role.External() {
		return nil, nil
	}
	if d.External == nil {
		return nil, executor.Fail(executor.ReasonUnavailable, "executor "+role.Executor+" is not available in this program")
	}
	ex, err := d.External(role)
	if err != nil {
		return nil, err
	}
	if ex == nil {
		return nil, executor.Fail(executor.ReasonUnavailable, "executor "+role.Executor+" is not available in this program")
	}
	desc := ex.Describe()
	if err := desc.Validate(); err != nil {
		return nil, err
	}
	if desc.Name != role.Executor {
		return nil, executor.Fail(executor.ReasonUnavailable, "executor "+role.Executor+" was configured, but the program provided "+desc.Name)
	}
	return &externalBuild{exec: ex, desc: desc, maxRounds: desc.Capabilities.MaxRounds}, nil
}

// defaultExternalRounds is the round cap of an external review whose executor sets none.
const defaultExternalRounds = 6

// selectReviewer is the reviewer the review role selects. The native role keeps the native
// reviewer (nil). An external role is served through the Deps.Reviewer seam when one is given,
// otherwise by the executor Deps.External provides for it; a program that cannot provide one
// stops with executor/unavailable before any run exists, and never reviews natively instead.
func selectReviewer(d Deps, role project.Role) (Reviewer, error) {
	if !role.External() {
		return nil, nil
	}
	if d.Reviewer != nil {
		return d.Reviewer, nil
	}
	if d.External == nil {
		return nil, executor.Fail(executor.ReasonUnavailable, "executor "+role.Executor+" is not available in this program; Kogen does not review with the native reviewer instead")
	}
	ex, err := d.External(role)
	if err != nil {
		return nil, err
	}
	if ex == nil {
		return nil, executor.Fail(executor.ReasonUnavailable, "executor "+role.Executor+" is not available in this program; Kogen does not review with the native reviewer instead")
	}
	desc := ex.Describe()
	if err := desc.ValidateRole(executor.RoleReview); err != nil {
		return nil, err
	}
	if desc.Name != role.Executor {
		return nil, executor.Fail(executor.ReasonUnavailable, "executor "+role.Executor+" was configured, but the program provided "+desc.Name)
	}
	caps, _ := desc.For(executor.RoleReview)
	max := caps.MaxRounds
	if max == 0 {
		max = defaultExternalRounds
	}
	return delegate{reviewer: review.NewExternal(ex, desc, max), exec: executorIdentity{Name: desc.Name, Version: desc.Version}}, nil
}

// task is the Build's task for an executor: the brief, the constraints Kogen keeps (the
// protected baseline, the excluded paths) and the builder's structured submission
// (SubmissionSchema), never Kogen's own builder prompt.
func (b *Attempt) task(brief executor.Brief) (executor.Task, error) {
	role := b.Config.Models["build"]
	approval, err := decodeBase64(b.ApprovalBytes)
	if err != nil {
		return executor.Task{}, err
	}
	t := executor.Task{
		Role: executor.RoleBuild, Root: b.Root, Brief: brief, Protected: b.builderProtected(), Excluded: b.Excluded,
		Model: role.Model, Effort: role.Effort, Approval: core.HashHex(approval), StartTree: b.Start, RunID: b.Run.ID,
		Home: b.s.Getenv("HOME"), Schema: json.RawMessage(SubmissionSchema),
	}
	if b.ext != nil {
		t.MaxRounds = b.ext.maxRounds
	}
	return t, nil
}

// startBuilder opens the builder's session for a fresh Build: the native conversation, or the
// configured external executor on a private artifacts folder in the run folder.
func (b *Attempt) startBuilder(ctx context.Context, brief executor.Brief) (executor.Session, error) {
	task, err := b.task(brief)
	if err != nil {
		return nil, err
	}
	if b.ext == nil {
		var tail []any
		if b.diag != nil {
			tail = []any{b.diag.message()}
		}
		if m := b.studioMessage(); m != nil {
			tail = append(tail, m)
		}
		return nativeExecutor{b: b, tail: tail}.Start(ctx, task, nil)
	}
	if b.diag != nil {
		// An external executor's first prompt is built from the brief alone: the frozen caller
		// diagnostic follows the authority in it, exactly the message the native builder gets.
		task.Brief.Stable += core.DiagnosticText(b.diag.message())
	}
	if m := b.studioMessage(); m != nil {
		task.Brief.Stable += core.DiagnosticText(m)
	}
	task.Dir = filepath.Join(b.Run.Dir, "executor")
	if err := os.MkdirAll(task.Dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(task.Dir, 0o700); err != nil {
		return nil, err
	}
	sess, err := b.ext.exec.Start(ctx, task, b.markExternalWrites(func(event map[string]any) {
		b.Run.Event(event)
		b.noteOpened(event)
		if event["event"] == "executor_tool" && event["unanswered"] != true {
			name, _ := event["name"].(string)
			args, _ := event["arguments"].(map[string]any)
			path, _ := args["file_path"].(string)
			if path == "" {
				path, _ = args["path"].(string)
			}
			b.toolProgress(name, path, toolFailed(event))
		}
	}))
	if err != nil {
		return nil, err
	}
	h := sess.Handle()
	if b.Executor == nil {
		b.Executor = &ExecutorState{
			Name: b.ext.desc.Name, Version: b.ext.desc.Version, SessionID: h.SessionID,
			// Unknown until a round has finished or has reported usage (countUsage).
			Usage: ExecutorUsage{State: executor.UsageUnknown, Source: b.ext.desc.Capabilities.Usage},
		}
	} else {
		b.Executor.SessionID = h.SessionID
	}
	return sess, nil
}

// diagnosticMessages are the messages that carry the frozen caller diagnostic to a reviewer,
// whichever executor built the candidate. A Build that was given `--context` holds it; a
// resumed native Build has only its saved builder window, whose opening is followed by it.
func (b *Attempt) diagnosticMessages() []any {
	if b.diag != nil {
		return []any{b.diag.message()}
	}
	if oc := b.WorkingContext["build"]; oc != nil && len(oc.Mandatory) > 1 {
		return oc.Mandatory[1:]
	}
	return nil
}

// runRound runs one builder round. An external round's context carries the Session's
// interrupt as its cause, so the executor can return the interrupt with its own exit code.
func (b *Attempt) runRound(ctx context.Context, sess executor.Session, in executor.Input) (res executor.RoundResult, err error) {
	snap, serr := b.saveRoundIndex()
	if serr != nil {
		return executor.RoundResult{}, serr
	}
	prev := b.roundIndex
	b.roundIndex = snap
	defer func() {
		rerr := b.releaseRoundIndex()
		b.roundIndex = prev
		if rerr != nil {
			err = errors.Join(err, rerr)
		}
	}()
	if b.ext == nil {
		return sess.Round(ctx, in)
	}
	return b.runGuardedRound(ctx, sess, in)
}

// runGuardedRound runs one external round of any role with Kogen's independent custody checks.
func (b *Attempt) runGuardedRound(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
	rctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := context.AfterFunc(b.s.Context(), func() { cancel(b.s.Err()) })
	defer stop()
	res, err := sess.Round(rctx, in)
	// Detection is independent of the executor's protocol: even a failed round may
	// have mutated protected files or moved HEAD before returning its error.
	if guardErr := b.BaselineIntact(); guardErr != nil {
		return res, guardErr
	}
	if err != nil || b.repo.Head() == "" || (res.Ending != executor.EndFinish && res.Ending != executor.EndNoCall && res.Ending != executor.EndBlocker) {
		if guardErr := b.headIntact(); guardErr != nil {
			return res, guardErr
		}
	}
	if err != nil {
		if e, ok := sys.AsError(err); ok && e.Class == "executor" && e.Reason == executor.ReasonInterrupted {
			if ie := b.s.Err(); ie != nil {
				return res, ie
			}
		}
		return res, err
	}
	return res, nil
}

// afterExternalRound is the Build's side of an external round: it records what the executor
// reported and checkpoints the round's boundary after runRound's custody checks. The round
// itself is only a claim; its verification, review and commit follow (roundEnd).
func (b *Attempt) afterExternalRound(res executor.RoundResult, rounds int) error {
	if res.Ending != executor.EndFinish && res.Ending != executor.EndNoCall && res.Ending != executor.EndBlocker {
		b.countFailedUsage(res.Usage)
		return executor.Fail(executor.ReasonProtocol, "executor "+b.ext.desc.Name+" returned the unknown round ending "+core.InspectString(string(res.Ending)))
	}
	b.recordExecutor(res, rounds)
	b.Run.Event(map[string]any{
		"event": "executor_round", "role": executor.RoleBuild, "round": b.Round, "executor": b.Executor.Name, "ending": string(res.Ending),
		"claim": res.Claim, "usage": res.Usage, "session_id": res.Handle.SessionID,
	})
	if res.Ending == executor.EndBlocker {
		if rc, _ := b.ext.desc.For(executor.RoleBuild); !rc.Blocker {
			return executor.Fail(executor.ReasonProtocol, "executor "+b.ext.desc.Name+" reported a protected-contract blocker, which it does not support")
		}
		var claim executor.BlockerClaim
		if res.Blocker != nil {
			claim = *res.Blocker
		}
		paths := make([]any, 0, len(claim.Paths))
		for _, p := range claim.Paths {
			paths = append(paths, p)
		}
		args := map[string]any{"paths": paths, "reason": claim.Reason, "evidence": claim.Evidence}
		if validBlocker(args, b.Baseline) {
			// A custody failure and a backed claim stop the Build; an unbacked claim is feedback.
			unbacked := ""
			if b.blockerCustody() == nil {
				var err error
				if unbacked, err = b.unbackedBlocker(args); err != nil {
					return err
				}
			}
			if unbacked == "" {
				// Checkpointed like the native stop, so recovery works on it unchanged.
				if err := b.Save(Continuation{Stage: StageBuilderVerify}); err != nil {
					return err
				}
				return b.stopBlocked(args, func() {})
			}
			b.blockerNote = unbacked
		} else {
			b.blockerNote = invalidBlockerMessage
		}
	}
	// The round's boundary: resume of an external executor's checkpoint is refused.
	return b.Save(Continuation{Stage: StageBuilderVerify})
}

// recordExecutor adds a finished round's reported identity and usage to the Build's executor
// state.
func (b *Attempt) recordExecutor(res executor.RoundResult, rounds int) {
	x := b.Executor
	if res.Handle.Version != "" {
		x.Version = res.Handle.Version
	}
	if res.Handle.SessionID != "" {
		x.SessionID = res.Handle.SessionID
	}
	b.countUsage(res.Usage)
	x.Rounds = rounds
}

// countFailedUsage counts the usage that came with a round that did not finish. A usage
// without any figure reports nothing and leaves the totals as they were.
func (b *Attempt) countFailedUsage(u executor.Usage) {
	if u.Input != nil || u.Cached != nil || u.Output != nil || u.Reasoning != nil || u.CostUSD != nil {
		b.countUsage(u)
	}
}

// countUsage adds one round's usage to the executor's totals. While no round has finished and
// no figure is known, the totals have not started: the usage becomes the total, as a sum with
// an unknown total would stay unknown.
func (b *Attempt) countUsage(u executor.Usage) {
	x := b.Executor
	total := x.Usage
	first := x.Rounds == 0 && total.Input == nil && total.Cached == nil && total.Output == nil &&
		total.Reasoning == nil && total.CostUSD == nil
	if first {
		total = ExecutorUsage{Input: core.Count(0), Cached: core.Count(0), Output: core.Count(0), Reasoning: core.Count(0),
			Source: total.Source, CostUSD: new(float64)}
	}
	x.Usage = total.Plus(u, first)
}

// executorUsageLine is the commit summary's account of an executor's usage: harness-reported figures and
// the harness's own cost estimate, never a bill.
func executorUsageLine(u ExecutorUsage) string {
	t := Tokens{Input: u.Input, Cached: u.Cached, Output: u.Output, Reasoning: u.Reasoning}
	cost := "unknown"
	if u.CostUSD != nil {
		cost = "$" + strconv.FormatFloat(*u.CostUSD, 'f', 4, 64)
	}
	return u.Source + "-reported tokens " + t.Line() + ", estimate " + cost
}
