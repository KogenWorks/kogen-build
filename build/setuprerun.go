package build

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-loop/loop"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

const setupOutputFirstLines = 20

func answersWithoutToolUse(calls []tools.Call) bool {
	return !slices.ContainsFunc(calls, func(c tools.Call) bool { return c.Name != loop.FinishTool && c.Name != "stuck" })
}

func onlySetupFailed(pass verify.Pass) (verify.CommandResult, bool) {
	i := slices.IndexFunc(pass.Setup, commandFailed)
	if i < 0 || !pass.Clean || len(pass.Moved) != 0 || !slices.Equal(pass.Failing, []string{pass.Setup[i].Name}) {
		return verify.CommandResult{}, false
	}
	return pass.Setup[i], true
}

func (b *Attempt) repeatSetupAfterUneditedAnswer(last verify.Pass) bool {
	if _, ok := onlySetupFailed(last); !ok || b.SetupRepair != "" {
		return false
	}
	b.noEdit.repeatingSetup = true
	b.s.Progress("kogen: round " + itoa(b.Round) + " made no edits and only setup failed; running the setup once more")
	return true
}

func (b *Attempt) repeatedSetupStop(pass verify.Pass) error {
	if !b.noEdit.repeatingSetup {
		return nil
	}
	b.noEdit.repeatingSetup = false
	failed, ok := onlySetupFailed(pass)
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimPrefix(failed.Name, "setup-"))
	if err != nil {
		return err
	}
	e := sys.Fail("environment", "setup_failed", fmt.Sprintf("Setup %s failed (status=%d).", failed.Name, failed.Status), 3)
	lines := strings.Split(strings.TrimSpace(failed.Output), "\n")
	first := strings.Join(lines[:min(len(lines), setupOutputFirstLines)], "\n")
	e.Lines = append(strings.Split(mask(verify.Cut(first)), "\n"),
		fmt.Sprintf("commands.setup[%d]: %s", n-1, mask(failed.Command)),
		"The setup failed again after an answer without an edit; no further builder request was made and edits are left in place.",
		"next: fix commands.setup in .kogen/project.yaml (commit the change) or install what the command needs, then start a fresh Build",
	)
	return e
}
