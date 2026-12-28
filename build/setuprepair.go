package build

import (
	"context"
	"regexp"
	"slices"
	"strings"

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
	b.s.Puts("setup fails before any edit and the Intent repairs setup: " + e.Detail + " The whole setup runs again on the candidate.")
	b.Run.Event(map[string]any{"event": "setup_repair", "failure": b.SetupRepair})
	return nil
}

func (b *Attempt) repairedSetup(ctx context.Context) error {
	if b.SetupRepair == "" {
		return nil
	}
	ready := b.readiness()
	if b.protected != nil {
		cfg, err := b.resultingConfig()
		if err != nil {
			return err
		}
		ready.Config = cfg
	}
	err := ready.Setup(ctx, b.s, b.Root, false)
	if e, ok := setupFailed(err); ok {
		last := len(e.Lines) - 1
		stop := sys.Fail("candidate", "setup_still_fails", "this setup command still fails on the candidate, so nothing was committed: "+
			e.Lines[last-1], 1)
		stop.Lines = e.Lines[:last-1]
		return stop
	}
	if err != nil {
		return err
	}
	if err := verify.RequireTools(b.s, b.deps.Tools, b.Root, ready.Config, true); err != nil {
		return err
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	b.SetupRepair = ""
	return nil
}

func (b *Attempt) setupRepairText() string {
	if b.SetupRepair == "" {
		return ""
	}
	return "# Setup fails on the unchanged tree\n\nThis change repairs it. Build runs the whole setup again on your candidate " +
		"before any check, and the Build fails if a command still fails.\n\n" + markdownFence(b.SetupRepair) + "\n" +
		b.SetupRepair + "\n" + markdownFence(b.SetupRepair) + "\n\n"
}

func setupFailed(err error) (*sys.Error, bool) {
	e, ok := sys.AsError(err)
	return e, ok && e.Class == "environment" && e.Reason == "setup_failed"
}
