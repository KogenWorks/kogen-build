package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

const setupRepairForm = "This change repairs setup: <reason>."

var setupRepairLine = regexp.MustCompile(`^This change repairs setup: \S.*\.$`)

func repairsSetup(intentText string) bool {
	return slices.ContainsFunc(proseLines(intentText), setupRepairLine.MatchString)
}

func (b *Attempt) setupAtStart(ctx context.Context) error {
	err := b.readiness().Setup(ctx, b.s, b.Root, false)
	e, ok := setupFailed(err)
	if !ok {
		return err
	}
	last := len(e.Lines) - 1
	if !repairsSetup(b.IntentText) {
		e.Lines[last] += "; to repair setup through a request instead, give it the standalone line `" + setupRepairForm + "`"
		return e
	}
	b.SetupRepair = strings.Join(append([]string{e.Detail}, e.Lines[:last]...), "\n")
	next := "the builder starts and the whole setup runs again on its candidate"
	if b.Proven != nil {
		next = "the proven commit is applied and the whole setup runs again on it"
	}
	b.s.Puts(strings.TrimSuffix(e.Detail, ".") + " before any edit and the Intent repairs setup, so " + next)
	b.Run.Event(map[string]any{"event": "setup_repair", "failure": b.SetupRepair})
	return nil
}

func (b *Attempt) repairedSetup(ctx context.Context) (*verify.Pass, error) {
	if b.SetupRepair == "" {
		return nil, nil
	}
	ready := b.readiness()
	ready.Config = b.verificationConfig()
	err := ready.Setup(ctx, b.s, b.Root, false)
	e, ok := setupFailed(err)
	if !ok {
		if err != nil {
			return nil, err
		}
		if err := verify.RequireTools(b.s, b.deps.Tools, b.Root, ready.Config, true); err != nil {
			return nil, err
		}
		return nil, b.BaselineIntact()
	}
	if err := b.BaselineIntact(); err != nil {
		return nil, err
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return nil, err
	}
	b.Pass++
	pass, err := b.failedSetupPass(b.Pass, tree, ready.Config, e)
	if err != nil {
		return nil, err
	}
	b.LastPass = pass
	return b.LastPass, b.Track()
}

func (b *Attempt) cleanSetupPass(ctx context.Context, passN int) (*verify.Pass, error) {
	if b.SetupRepair == "" {
		return nil, nil
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "kogen-clean-setup-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	scratch := filepath.Join(dir, "checkout")
	if _, err := b.repo.MaterializeOnBase(b.Start, tree, scratch); err != nil {
		return nil, err
	}
	ready := b.readiness()
	ready.Config = b.verificationConfig()
	err = ready.Setup(ctx, b.s, scratch, false)
	e, ok := setupFailed(err)
	if !ok {
		if err != nil {
			return nil, err
		}
		if err := verify.RequireTools(b.s, b.deps.Tools, scratch, ready.Config, true); err != nil {
			return nil, err
		}
		return nil, b.BaselineIntact()
	}
	if err := b.BaselineIntact(); err != nil {
		return nil, err
	}
	return b.failedSetupPass(passN, tree, ready.Config, e)
}

func (b *Attempt) failedSetupPass(passN int, tree string, cfg *project.Config, e *sys.Error) (*verify.Pass, error) {
	var n, status int
	if _, err := fmt.Sscanf(e.Detail, "Setup setup-%d failed (status=%d).", &n, &status); err != nil {
		return nil, e
	}
	failed := verify.CommandResult{Name: fmt.Sprintf("setup-%d", n), Command: cfg.Setup[n-1], Status: status,
		Output: strings.Join(e.Lines[:len(e.Lines)-2], "\n")}
	b.setupFailing = &failed
	return &verify.Pass{N: passN, Tree: tree, Clean: true, Model: verify.ModelNotRun,
		Setup: []verify.CommandResult{failed}, Failing: []string{failed.Name}}, nil
}

func (b *Attempt) setupFeedback(stage string, pass verify.Pass) (string, error) {
	if b.ext != nil {
		if err := b.externalStalled(stage, pass); err != nil {
			return "", err
		}
	}
	if err := b.repeatedFailure(stage, pass); err != nil {
		return "", err
	}
	b.remember(stage, pass)
	b.Repairs++
	return b.PassFeedback(pass, "finish"), b.Track()
}

func (b *Attempt) setupOutcome(pass verify.Pass) {
	if b.SetupRepair == "" {
		return
	}
	if i := slices.IndexFunc(pass.Setup, commandFailed); i >= 0 {
		b.setupFailing = &pass.Setup[i]
		return
	}
	b.SetupRepair, b.setupFailing = "", nil
}

func commandFailed(c verify.CommandResult) bool { return c.Status != 0 }

func (b *Attempt) setupStillFails(e *sys.Error) *sys.Error {
	if b.setupFailing == nil || e.Class != "candidate" || e.Reason != "no_progress" && e.Reason != "executor_round_limit" {
		return e
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(b.setupFailing.Name, "setup-"))
	stop := sys.Fail("candidate", "setup_still_fails", "this setup command still fails on the candidate, so nothing was committed: "+
		fmt.Sprintf("commands.setup[%d]: %s", n-1, mask(b.setupFailing.Command)), 1)
	stop.Lines = append(strings.Split(mask(verify.Diagnostic(b.setupFailing.Output)), "\n"), "the builder stopped as "+e.Reason+": "+e.Detail)
	return stop
}

func (b *Attempt) setupRepairText() string {
	if b.SetupRepair == "" {
		return ""
	}
	return "# Setup fails on the unchanged tree\n\nThis change repairs it. Build runs the whole setup again on your candidate " +
		"before any check, and nothing lands while a command still fails.\n\n" + markdownFence(b.SetupRepair) + "\n" +
		b.SetupRepair + "\n" + markdownFence(b.SetupRepair) + "\n\n"
}

func setupFailed(err error) (*sys.Error, bool) {
	e, ok := sys.AsError(err)
	return e, ok && e.Class == "environment" && e.Reason == "setup_failed"
}
