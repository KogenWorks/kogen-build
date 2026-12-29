package build

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-verification/verify"
)

// affectedStageID names the pass of the checks' affected commands: an ordinary stage pass of
// verification (verifyStage) over the `affected:` commands of the project's checks, run before
// the whole gate of a builder pass. It exists only for a Build with no declared stages.
const affectedStageID = "affected"

// affectedCommands are the affected commands of the checks, in configured order.
func affectedCommands(checks []project.Check) []string {
	var out []string
	for _, c := range checks {
		if c.Affected != "" {
			out = append(out, c.Affected)
		}
	}
	return out
}

// affectedFirst runs the affected commands of the checks after a builder round, before the whole
// gate. It returns the red pass and the feedback for the builder when they fail (ran and red);
// a green pass, a Build with declared stages or allowed protected edits, and a project whose
// checks have no affected command, leave the whole gate to run as before.
func (b *Attempt) affectedFirst(ctx context.Context) (pass verify.Pass, feedback string, red bool, err error) {
	if b.StageProgress != nil || len(b.StagePlan) != 0 || len(b.AllowedProtected) > 0 {
		return verify.Pass{}, "", false, nil
	}
	commands := affectedCommands(b.Config.Checks)
	if len(commands) == 0 {
		return verify.Pass{}, "", false, nil
	}
	if why, err := b.affectedUnsafe(); err != nil {
		return verify.Pass{}, "", false, err
	} else if why != "" {
		b.s.Progress("kogen: affected checks skipped, the whole gate runs: " + why)
		return verify.Pass{}, "", false, nil
	}
	b.s.Progress(fmt.Sprintf("kogen: affected checks (%d) before the whole gate", len(commands)))
	pass, err = b.verifyStage(ctx, stageDef{ID: affectedStageID, Checks: slices.Clone(commands)})
	if err != nil {
		return verify.Pass{}, "", false, err
	}
	b.Run.Event(map[string]any{
		"event": "affected_pass", "pass": pass.N, "tree": pass.Tree, "green": pass.Green,
		"failing": core.NonNil(pass.Failing), "not_run": core.NonNil(pass.NotRun),
	})
	if pass.Green {
		b.s.Progress("kogen: affected checks passed; running the whole gate")
		return pass, "", false, nil
	}
	b.s.Progress("kogen: affected checks failed; the whole gate was not run")
	// A red affected pass is handled as a red pass of the whole gate would be.
	if err := b.hostOrBaseStop(pass); err != nil {
		return verify.Pass{}, "", false, err
	}
	if b.ext != nil {
		if err := b.externalStalled("", pass); err != nil {
			return verify.Pass{}, "", false, err
		}
	}
	if err := b.repeatedFailure("", pass); err != nil {
		return verify.Pass{}, "", false, err
	}
	b.remember("", pass)
	notice := b.unmovedNotice("", pass)
	b.Repairs++
	return pass, withNotice(notice, b.PassFeedback(pass, "finish")), true, nil
}

// affectedUnsafe says why the affected commands cannot stand in for this round's whole gate:
// the builder changed configuration, a lock file or a migration since the Build started (the
// first such path is named), or the changes cannot be read. "" when they can.
func (b *Attempt) affectedUnsafe() (string, error) {
	tree, err := snapshotTree(b.checkRepo(), b.Start, b.Excluded)
	if err != nil {
		return "", err
	}
	paths, err := b.checkRepo().Changed(b.Start, tree)
	if err != nil {
		return "", err
	}
	slices.Sort(paths)
	own := ".kogen/intents/" + b.Slug + "/"
	for _, p := range paths {
		// The Build's own approved Intent and its acceptance files are in the candidate from the
		// start; they are not the builder's edits.
		if strings.HasPrefix(p, own) || slices.Contains(b.intent.Acceptance, p) || slices.Contains(b.Baseline, p) {
			continue
		}
		if fullGatePath(p) {
			return p + " changed", nil
		}
	}
	return "", nil
}

// fullGatePaths are the base names of files whose change can alter every check's result.
var fullGatePaths = []string{"go.mod", "go.sum", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "Cargo.lock", "mix.lock"}

// fullGatePath is whether a changed path is configuration, a lock file or a migration: .kogen/**,
// config/**, *.lock, the lock files and module files named in fullGatePaths, priv/repo/migrations/**
// and **/migrations/**.
func fullGatePath(p string) bool {
	p = path.Clean(p)
	if strings.HasPrefix(p, ".kogen/") || strings.HasPrefix(p, "config/") {
		return true
	}
	base := path.Base(p)
	if strings.HasSuffix(base, ".lock") || slices.Contains(fullGatePaths, base) {
		return true
	}
	// priv/repo/migrations/** is also **/migrations/**.
	return slices.Contains(strings.Split(path.Dir(p), "/"), "migrations")
}
