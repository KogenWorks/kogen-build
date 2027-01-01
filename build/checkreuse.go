package build

import (
	"context"
	"slices"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

// The check ledger: within one Build and its resumes, a configured check that passed is
// recorded under its key (the check, the tree and the environment that can change the result),
// and a later whole-Intent pass on the same key reuses the record instead of running the check
// again. Only an execution that exited 0 is ever recorded, so a check is never skipped on a
// tree it has not passed on.

// checkResult is one ledger record: a passed execution of a configured check.
type checkResult struct {
	Name        string `json:"name"`
	Command     string `json:"command"`
	Tree        string `json:"tree"`
	Environment string `json:"environment"`
	Key         string `json:"key"`
	Output      string `json:"output"`
}

func checkKey(name, command, tree, environment string) string {
	return verify.CheckKey(name, command, tree, environment)
}

func toolEnv(t verify.Tools) map[string]string { return t.Env() }

func (b *Attempt) commandEnv() map[string]string {
	return verify.CommandEnv(b.s, b.deps.Tools)
}

func toolchainIdentity(env map[string]string) string {
	return verify.ToolchainIdentity(env)
}

func checkEnvironment(toolchain string, c project.Check) string {
	return verify.CheckEnvironment(toolchain, c)
}

// checkPoint is the tree and the environment of every configured check at one moment.
type checkPoint struct {
	tree string
	envs []string // by configured check
}

func (p checkPoint) equal(o checkPoint) bool { return p.tree == o.tree && slices.Equal(p.envs, o.envs) }

// checkRepo is the Build's Git, or the checkout's own for an Attempt made without one.
func (b *Attempt) checkRepo() *git.Repo {
	if b.repo != nil {
		return b.repo
	}
	return git.New(b.Root, b.s.Env)
}

// checkPoint computes the tree and the environment of every configured check.
func (b *Attempt) checkPoint() (checkPoint, error) {
	tree, err := snapshotTree(b.checkRepo(), b.Start, b.Excluded)
	if err != nil {
		return checkPoint{}, err
	}
	toolchain := toolchainIdentity(b.commandEnv())
	p := checkPoint{tree: tree, envs: make([]string, len(b.Config.Checks))}
	for i, c := range b.Config.Checks {
		p.envs[i] = checkEnvironment(toolchain, c)
	}
	return p, nil
}

// ledgerFind is the record of a check on exactly this command, tree and environment.
func (b *Attempt) ledgerFind(c project.Check, tree, environment string) (checkResult, bool) {
	for _, r := range b.CheckResults {
		if r.Name == c.Name && r.Command == c.Run && r.Tree == tree && r.Environment == environment {
			return r, true
		}
	}
	return checkResult{}, false
}

// ledgerRecord keeps a passed execution of a configured check, replacing that check's previous
// record.
func (b *Attempt) ledgerRecord(c project.Check, p checkPoint, i int, output string) checkResult {
	r := checkResult{Name: c.Name, Command: c.Run, Tree: p.tree, Environment: p.envs[i],
		Key: checkKey(c.Name, c.Run, p.tree, p.envs[i]), Output: verify.Cap(output)}
	for j := range b.CheckResults {
		if b.CheckResults[j].Name == c.Name {
			b.CheckResults[j] = r
			return r
		}
	}
	b.CheckResults = append(b.CheckResults, r)
	return r
}

// recordPassed records every configured check of results that exited 0.
func (b *Attempt) recordPassed(p checkPoint, results []verify.CommandResult) {
	snapshot := b.hostKeyer(p.tree)
	for _, r := range results {
		if r.Status != 0 {
			continue
		}
		for i, c := range b.Config.Checks {
			if c.Name == r.Name && c.Run == r.Command {
				b.hostLedgerWrite(b.ledgerRecord(c, p, i, r.Output), snapshot(c.Run))
			}
		}
	}
}

func (b *Attempt) recordPassedForTree(tree string, results []verify.CommandResult) {
	if tree == "" || len(b.Config.Checks) == 0 {
		return
	}
	toolchain := toolchainIdentity(b.commandEnv())
	envs := make([]string, len(b.Config.Checks))
	for i, c := range b.Config.Checks {
		envs[i] = checkEnvironment(toolchain, c)
	}
	p := checkPoint{tree: tree, envs: envs}
	snapshot := b.hostKeyer(tree)
	for _, r := range results {
		if r.Status != 0 {
			continue
		}
		for i, c := range b.Config.Checks {
			if c.Name == r.Name && c.Run == r.Command && !b.readsOwnIntent(c) {
				b.hostLedgerWrite(b.ledgerRecord(c, p, i, r.Output), snapshot(c.Run))
			}
		}
	}
}

// reuseDecision is what a whole-Intent pass decided before it ran: the point it was decided at,
// the required configured indices in configured order, the checks reused (by configured index)
// and the checks to run, targeted first.
type reuseDecision struct {
	point    checkPoint
	required []int
	reused   map[int]checkResult
	run      []project.Check
}

// decideReuse reuses every required check the ledger holds a record of on the pass's tree and
// environment, logs each reuse and orders the rest: the checks the last whole-Intent pass
// failed first, then the others, each in configured order.
func (b *Attempt) decideReuse(p checkPoint, required []int) reuseDecision {
	d := reuseDecision{point: p, required: required, reused: map[int]checkResult{}}
	snapshot := b.hostKeyer(p.tree)
	for _, i := range required {
		c := b.Config.Checks[i]
		r, ok := b.ledgerFind(c, p.tree, p.envs[i])
		if !ok {
			r, ok = b.hostLedgerFind(c, p.tree, p.envs[i], snapshot(c.Run))
		}
		if ok {
			d.reused[i] = r
			key := checkKey(c.Name, c.Run, p.tree, p.envs[i])
			message := "baseline reused: " + c.Name + " " + key
			b.Run.Event(map[string]any{"event": "check_reuse", "name": c.Name, "command": c.Run, "key": key, "tree": p.tree,
				"pass": b.Pass, "message": message})
			b.s.Progress("kogen: " + message)
		}
	}
	failed := map[string]bool{}
	if b.LastPass != nil {
		for _, r := range b.LastPass.Checks {
			if r.Status != 0 {
				failed[r.Name] = true
			}
		}
	}
	for _, targeted := range []bool{true, false} {
		for _, i := range required {
			c := b.Config.Checks[i]
			if _, ok := d.reused[i]; !ok && failed[c.Name] == targeted {
				d.run = append(d.run, c)
			}
		}
	}
	return d
}

// account is the pass the Build keeps for a pass verify made over the checks of d.run: every
// required check in configured order (a reused one as its recorded pass, an executed one as
// its result, one that neither ran nor was reused absent), and the NotRun, Failing and Green
// that follow. A policy skip is not a command result, a reused success or NotRun.
func (b *Attempt) account(d reuseDecision, pass verify.Pass) verify.Pass {
	configured := map[string]bool{}
	for _, c := range b.Config.Checks {
		configured[c.Name] = true
	}
	reused := d.reused
	if pass.Tree != d.point.tree {
		reused = nil
	}
	notRun, failing := []string{}, []string{}
	for _, n := range pass.NotRun {
		if !configured[n] {
			notRun = append(notRun, n)
		}
	}
	for _, n := range pass.Failing {
		if !configured[n] {
			failing = append(failing, n)
		}
	}
	checks := slices.DeleteFunc(slices.Clone(pass.Checks), func(r verify.CommandResult) bool { return configured[r.Name] })
	var absent, red []string
	for _, i := range d.required {
		c := b.Config.Checks[i]
		if r, ok := reused[i]; ok {
			checks = append(checks, verify.CommandResult{Name: c.Name, Command: c.Run, Output: r.Output})
			continue
		}
		at := slices.IndexFunc(pass.Checks, func(r verify.CommandResult) bool { return r.Name == c.Name })
		if at < 0 {
			absent = append(absent, c.Name)
			continue
		}
		checks = append(checks, pass.Checks[at])
		if pass.Checks[at].Status != 0 {
			red = append(red, c.Name)
		}
	}
	out := pass
	out.Checks = append([]verify.CommandResult{}, checks...)
	out.NotRun = append(notRun, absent...)
	out.Failing = append(failing, red...)
	out.Green = pass.Green && pass.Tree == d.point.tree && len(absent) == 0
	return out
}

// verifyReusing selects the applicable checks for the candidate tree, records the plan, runs
// verify over the required checks the ledger cannot answer, targeted first, and accounts for
// the required suite.
func (b *Attempt) verifyReusing(ctx context.Context, in verify.Input) (verify.Pass, error) {
	if b.freshCorrection {
		b.CheckResults = nil
	}
	p, err := b.checkPoint()
	if err != nil {
		return verify.Pass{}, err
	}
	sel, err := b.checkApplicability(p.tree)
	if err != nil {
		return verify.Pass{}, err
	}
	b.logCheckPlan(p.tree, sel)
	d := b.decideReuse(p, sel.required)
	cfg := *in.Config
	cfg.Checks = d.run
	in.Config = &cfg
	pass, err := b.verifyProgress(ctx, in)
	if err != nil {
		return verify.Pass{}, err
	}
	if pass.Tree == d.point.tree && len(pass.Moved) == 0 {
		b.recordPassed(d.point, pass.Checks)
	}
	return b.account(d, pass), nil
}
