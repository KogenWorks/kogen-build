package build

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// One-time proofs: an Intent declares, under a `## One-time proofs` heading, bullets of the
// form "- <name>: `<command>`". Each command runs in the repository root in every
// verification pass and exits 0 when the removed item is absent. A proof is a check result of
// the pass (name, command, status, output) and no file is added to the repository for it.
//
// A pure-removal package has no acceptance.feature and at least one proof. The consumed
// libraries still open acceptance.feature on disk, so Build handles such a package at its own
// call sites, without writing into the checkout and without depending on Shape:
//   - the verification pass runs as a scoped pass over the configured checks (verify.Verify
//     always runs the acceptance runner on the feature file) and is completed by
//     pureRemovalPass, which records an empty, passed acceptance;
//   - the completeness check (stateComplete) expects no scenarios;
//   - the independent review reads the checkout through a mirror outside it (isolateFeature).
//
// What should change upstream: kogen-coordinator project.CheckIntent should accept a missing
// acceptance.feature when the Intent declares one-time proofs; kogen-verification
// verify.Verify should skip the acceptance item, verify.Pass.Complete accept a pass with no
// acceptance and verify.Readiness.Check not require the feature, when the Intent has none;
// kogen-review review.Independent (MaterialOf) should not read acceptance.feature when it is
// absent. Once they do, the call-site handling here is removed.

var proofLineRe = regexp.MustCompile("^- (.+?): `([^`]+)`\\s*$")

// oneTimeProofs are the valid one-time proofs of the Intent text, in declaration order.
func oneTimeProofs(text string) []project.Check {
	var out []project.Check
	in := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "## ") {
			in = strings.TrimSpace(line[3:]) == "One-time proofs"
			continue
		}
		if !in {
			continue
		}
		if m := proofLineRe.FindStringSubmatch(line); m != nil && strings.TrimSpace(m[1]) != "" && strings.TrimSpace(m[2]) != "" {
			out = append(out, project.Check{Name: strings.TrimSpace(m[1]), Run: strings.TrimSpace(m[2])})
		}
	}
	return out
}

func featureAbsent(root, slug string) bool {
	_, err := os.Stat(filepath.Join(root, project.FeaturePath(slug)))
	return errors.Is(err, fs.ErrNotExist)
}

// pureRemoval is whether the package has no acceptance.feature, an empty Acceptance: list, and
// declares at least one valid one-time proof.
func (s *State) pureRemoval() bool {
	if len(oneTimeProofs(s.IntentText)) == 0 || !featureAbsent(s.Root, s.Slug) {
		return false
	}
	intent, err := stateIntent(s)
	return err == nil && len(intent.Acceptance) == 0
}

// missingAcceptance is the refusal of a package without acceptance.feature that is not a valid
// pure-removal package (empty Acceptance: list and at least one valid one-time proof).
func missingAcceptance(root, slug string, intent *project.Intent) error {
	if !featureAbsent(root, slug) {
		return nil
	}
	if intent != nil && len(intent.Acceptance) > 0 {
		return sys.Fail("intent", "missing_acceptance", project.FeaturePath(slug)+" does not exist, but Acceptance: is not empty; restore the acceptance feature or clear Acceptance: and declare a one-time proof under ## One-time proofs", 1)
	}
	text := ""
	if intent != nil {
		text = intent.Text
	}
	if len(oneTimeProofs(text)) == 0 {
		return sys.Fail("intent", "missing_acceptance", project.FeaturePath(slug)+" does not exist and the Intent declares no one-time proof (a bullet `- <name>: `<command>`` under ## One-time proofs); add the acceptance feature or a one-time proof", 1)
	}
	return nil
}

// verifyPureRemoval is a verification pass of a package without acceptance.feature: the
// configured checks as a scoped pass, recorded under their own names.
func (b *Attempt) verifyPureRemoval(ctx context.Context, in verify.Input) (verify.Pass, error) {
	checks := in.Config.Checks
	stage := &verify.Stage{ID: "removal"}
	for _, c := range checks {
		stage.Checks = append(stage.Checks, c.Run)
	}
	in.Stage = stage
	pass, err := b.verifyProgress(ctx, in)
	if err != nil {
		return pass, err
	}
	return pureRemovalPass(pass, checks), nil
}

// pureRemovalPass renames the scoped pass's checks to the configured names and records the
// acceptance of a package with no scenarios as passed and the model as not applicable.
func pureRemovalPass(p verify.Pass, checks []project.Check) verify.Pass {
	rename := func(name string) string {
		if n, ok := strings.CutPrefix(name, "stage-removal-"); ok {
			if i, err := strconv.Atoi(n); err == nil && i >= 1 && i <= len(checks) {
				return checks[i-1].Name
			}
		}
		return name
	}
	renameResults := func(in []verify.CommandResult) []verify.CommandResult {
		if in == nil {
			return nil
		}
		out := make([]verify.CommandResult, len(in))
		for i, r := range in {
			r.Name = rename(r.Name)
			out[i] = r
		}
		return out
	}
	renameNames := func(in []string) []string {
		if in == nil {
			return nil
		}
		out := make([]string, len(in))
		for i, n := range in {
			out[i] = rename(n)
		}
		return out
	}
	p.Checks = renameResults(p.Checks)
	p.Speculative = renameResults(p.Speculative)
	p.Cancelled = renameResults(p.Cancelled)
	p.NotRun = renameNames(p.NotRun)
	p.Failing = renameNames(p.Failing)
	p.ExecutionOrder = renameNames(p.ExecutionOrder)
	p.Acceptance = &verify.Acceptance{Scenarios: []verify.ScenarioResult{}, Problems: []string{}, BindingProblems: []string{}}
	p.Model = verify.ModelNone
	return p
}

// runProofs runs every one-time proof of the Intent in the repository root and records each as
// a check result at the end of the pass, failing the pass when one exits nonzero. Every proof
// runs, so that one pass shows every problem.
func (b *Attempt) runProofs(ctx context.Context, pass *verify.Pass) error {
	if !pass.Clean || pass.Tree == "" {
		return nil
	}
	for _, proof := range oneTimeProofs(b.IntentText) {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.s.Progress("kogen: one-time proof " + proof.Name)
		res, err := b.s.Run(proof.Run, b.Root, sys.Options{Env: toolEnv(b.deps.Tools), KillGroupOnExit: true})
		if err != nil {
			return err
		}
		pass.Checks = append(pass.Checks, verify.CommandResult{Name: proof.Name, Command: proof.Run, Status: res.Status, Output: verify.Cap(res.Output)})
		if res.Status != 0 {
			pass.Failing = append(pass.Failing, proof.Name)
			pass.Green = false
			b.s.Progress(fmt.Sprintf("kogen: one-time proof %s failed, exit %d", proof.Name, res.Status))
		}
	}
	return nil
}

// oneTimeProofRecords lists each declared one-time proof and its outcome from the latest pass.
func (b *Attempt) oneTimeProofRecords() []map[string]any {
	proofs := oneTimeProofs(b.IntentText)
	if len(proofs) == 0 || b.LastPass == nil {
		return nil
	}
	records := make([]map[string]any, 0, len(proofs))
	for _, pr := range proofs {
		rec := map[string]any{"name": pr.Name, "command": pr.Run, "outcome": "not_run"}
		for _, c := range b.LastPass.Checks {
			if c.Name == pr.Name && c.Command == pr.Run {
				rec["status"] = c.Status
				if c.Status == 0 {
					rec["outcome"] = "passed"
				} else {
					rec["outcome"] = "failed"
				}
				break
			}
		}
		records = append(records, rec)
	}
	return records
}

// failingOneTimeProofLines formats each failing one-time proof from the latest pass with its
// name, command and exit status for stop output.
func (b *Attempt) failingOneTimeProofLines() []string {
	proofs := oneTimeProofs(b.IntentText)
	if len(proofs) == 0 || b.LastPass == nil {
		return nil
	}
	var lines []string
	for _, pr := range proofs {
		for _, c := range b.LastPass.Checks {
			if c.Name == pr.Name && c.Command == pr.Run && c.Status != 0 {
				lines = append(lines, fmt.Sprintf("  one-time proof %s (%s): failed, exit status %d", c.Name, c.Command, c.Status))
				break
			}
		}
	}
	return lines
}

// withoutProofs is the pass without its trailing one-time proof results, and whether they are
// the Intent's proofs, in order, all passed.
func withoutProofs(p *verify.Pass, proofs []project.Check) (verify.Pass, bool) {
	base := *p
	if len(proofs) == 0 {
		return base, true
	}
	if len(p.Checks) < len(proofs) {
		return base, false
	}
	tail := p.Checks[len(p.Checks)-len(proofs):]
	for i, proof := range proofs {
		if tail[i].Name != proof.Name || tail[i].Command != proof.Run || tail[i].Status != 0 {
			return base, false
		}
	}
	base.Checks = p.Checks[:len(p.Checks)-len(proofs)]
	return base, true
}

// isolateFeature gives the independent review a root without writing into the checkout when the
// package has no acceptance.feature: a mirror outside the checkout whose entries link to the
// checkout's, plus a placeholder acceptance.feature. The cleanup removes the mirror.
func (b *Attempt) isolateFeature(in *review.Input) (func(), error) {
	if !featureAbsent(b.Root, b.Slug) {
		return func() {}, nil
	}
	dir, err := os.MkdirTemp("", "kogen-review-root-")
	if err != nil {
		return nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	feature := project.FeaturePath(b.Slug)
	if err := mirrorExcept(b.Root, dir, strings.Split(filepath.ToSlash(filepath.Dir(feature)), "/")); err != nil {
		cleanup()
		return nil, err
	}
	text := "# This Intent has no acceptance scenarios: it is a pure removal verified by its one-time proofs.\n"
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(feature)), []byte(text), 0o644); err != nil {
		cleanup()
		return nil, err
	}
	in.Candidate.Root = dir
	return cleanup, nil
}

// mirrorExcept links every entry of src into dst, except the directories along parts, which are
// created and mirrored in turn.
func mirrorExcept(src, dst string, parts []string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		from, to := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		if len(parts) > 0 && e.Name() == parts[0] && e.IsDir() {
			if err := os.Mkdir(to, 0o755); err != nil {
				return err
			}
			if err := mirrorExcept(from, to, parts[1:]); err != nil {
				return err
			}
			continue
		}
		if err := os.Symlink(from, to); err != nil {
			return err
		}
	}
	if len(parts) > 0 {
		if err := os.MkdirAll(filepath.Join(dst, filepath.Join(parts...)), 0o755); err != nil {
			return err
		}
	}
	return nil
}
