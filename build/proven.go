package build

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

const provenFence = "```kogen-commit"

var provenTree = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

type ProvenCommit struct {
	Patch     string `json:"patch"`
	Tree      string `json:"tree"`
	Candidate string `json:"candidate,omitempty"`
}

func provenRequest(intent string) (*ProvenCommit, error) {
	if !review.IsRequestIntent(intent) {
		return nil, nil
	}
	lines := strings.Split(strings.ReplaceAll(intent, "\r\n", "\n"), "\n")
	at := topLevelProvenFence(lines)
	if at < 0 {
		return nil, nil
	}
	if at+2 < len(lines) && lines[at+2] == "```" {
		if f := strings.Fields(lines[at+1]); len(f) == 2 && provenTree.MatchString(f[1]) {
			return &ProvenCommit{Patch: f[0], Tree: f[1]}, nil
		}
	}
	return nil, sys.Fail("intent", "proven_commit", "the kogen-commit block must hold one line, \"<patch file> <root tree hash>\", and close with ```", 1)
}

func topLevelProvenFence(lines []string) int {
	at, open := -1, ""
	for i, line := range lines {
		if open != "" {
			if closesFence(line, open) {
				open = ""
			}
			continue
		}
		if line == provenFence {
			at = i
		}
		if marker, ok := fenceMarker(line); ok {
			open = marker
		}
	}
	return at
}

func fenceMarker(line string) (string, bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return "", false
	}
	for _, c := range []string{"`", "~"} {
		n := len(trimmed) - len(strings.TrimLeft(trimmed, c))
		if n >= 3 && (c != "`" || !strings.Contains(trimmed[n:], c)) {
			return trimmed[:n], true
		}
	}
	return "", false
}

func closesFence(line, fence string) bool {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || !strings.HasPrefix(trimmed, fence) {
		return false
	}
	return strings.Trim(strings.TrimLeft(trimmed, fence[:1]), " \t") == ""
}

func buildRoleNamesFor(proven *ProvenCommit) []string {
	if proven != nil {
		return buildRoleNames[1:]
	}
	return buildRoleNames
}

func checkProven(repo *git.Repo, start string, p *ProvenCommit) error {
	if !providedPath(p.Patch) {
		return missingPatch(p.Patch)
	}
	root, err := os.OpenRoot(repo.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if !isRegularFile(root, p.Patch) {
		return missingPatch(p.Patch)
	}
	tree, err := appliedTree(repo, start, filepath.Join(repo.Dir, filepath.FromSlash(p.Patch)), p.Patch)
	if err != nil {
		return err
	}
	if tree != p.Tree {
		return sys.Fail("candidate", "proven_tree", p.Patch+" gives tree "+tree+", not the named "+p.Tree+"; update the tree hash in the kogen-commit block or regenerate the patch", 1)
	}
	return nil
}

func missingPatch(name string) error {
	return sys.Fail("intent", "proven_patch", name+" is not a patch file in the checkout; name a patch file in the checkout in the kogen-commit block", 1)
}

func isRegularFile(root *os.Root, p string) bool {
	parts := strings.Split(p, "/")
	for n := range parts {
		info, err := root.Lstat(strings.Join(parts[:n+1], "/"))
		if err != nil || (n < len(parts)-1 && !info.IsDir()) || (n == len(parts)-1 && !info.Mode().IsRegular()) {
			return false
		}
	}
	return true
}

func appliedTree(repo *git.Repo, start, patchFile, patchName string) (string, error) {
	index := sys.TmpPath("kogen-proven-index")
	defer os.Remove(index)
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := repo.OKEnv(env, "read-tree", start); err != nil {
		return "", err
	}
	if _, err := repo.OKEnv(env, "apply", "--cached", "--whitespace=nowarn", patchFile); err != nil {
		return "", sys.Fail("candidate", "proven_apply", "patch "+patchName+" does not apply to "+start+": "+err.Error()+"; regenerate the patch against HEAD", 1)
	}
	out, err := repo.OKEnv(env, "write-tree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func changedBetween(repo *git.Repo, from, to string, paths ...string) ([]string, error) {
	out, err := repo.OK(append([]string{"diff", "--name-only", "--no-renames", "-z", from, to, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(strings.Split(out, "\x00"), func(p string) bool { return p == "" }), nil
}

func (b *Attempt) applyProven() error {
	if err := b.provenBaseMoved(); err != nil {
		return err
	}
	p := b.Proven
	file := filepath.Join(b.Root, filepath.FromSlash(p.Patch))
	if _, err := b.repo.OK("apply", "--whitespace=nowarn", file); err != nil {
		return sys.Fail("candidate", "proven_apply", "patch "+p.Patch+" does not apply to the checkout: "+err.Error()+"; regenerate the patch against HEAD", 1)
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	candidate, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return err
	}
	differs, err := changedBetween(b.repo, candidate, p.Tree, ".", ":(exclude)"+filepath.ToSlash(project.IntentDir(b.Slug)))
	if err != nil {
		return err
	}
	if len(differs) > 0 {
		return sys.Fail("candidate", "proven_tree", "the checkout does not hold the proven patch: "+strings.Join(differs[:min(20, len(differs))], ", "), 1)
	}
	p.Candidate = candidate
	b.Run.Event(map[string]any{"event": "proven_patch", "patch": p.Patch, "tree": p.Tree})
	return nil
}

func (b *Attempt) landProven(ctx context.Context) error {
	b.s.Puts("applying " + b.Proven.Patch + " " + short(b.Proven.Tree))
	b.Phase = "building"
	if err := b.applyProven(); err != nil {
		return err
	}
	if err := b.requireScenariosPresent(); err != nil {
		return err
	}
	if err := b.Track(); err != nil {
		return err
	}
	failed, err := b.repairedSetup(ctx)
	if err != nil {
		return err
	}
	if failed != nil {
		return provenRed(b.PassFeedback(*failed, "finish"))
	}
	feedback, landed, err := route.Cycle(ctx, steps{b}, false)
	if err != nil || landed {
		return err
	}
	return provenRed(feedback)
}

func provenRed(feedback string) error {
	return sys.Fail("candidate", "proven_red", "the proven commit fails verification and nothing was committed:\n"+feedback, 1)
}

func (b *Attempt) provenBaseMoved() error {
	if b.Proven == nil || b.repo.Head() == b.Start {
		return nil
	}
	return sys.Fail("candidate", "proven_base", "HEAD moved from "+b.Start+", the base of the proven commit; nothing was committed; rebase and prove it again", 1)
}

func (b *Attempt) provenUnchanged(tree string) error {
	if err := b.provenBaseMoved(); err != nil {
		return err
	}
	if b.Proven == nil || tree == b.Proven.Candidate {
		return nil
	}
	return sys.Fail("candidate", "proven_changed", "Review or a check changed the proven commit; nothing was committed; "+b.treeDrift(tree, b.Proven.Candidate), 1)
}

func (b *Attempt) provenHeld(pass verify.Pass) error {
	if b.Proven == nil {
		return nil
	}
	if len(pass.Moved) > 0 {
		return sys.Fail("candidate", "proven_changed", "a check changed the proven commit; nothing was committed: "+strings.Join(pass.Moved[:min(20, len(pass.Moved))], ", "), 1)
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return err
	}
	return b.provenUnchanged(tree)
}

func (b *Attempt) provenMessages() []any {
	if b.Proven == nil {
		return nil
	}
	return []any{map[string]any{"role": "user", "content": "The candidate is proven patch " + b.Proven.Patch + " (tree " + b.Proven.Tree +
		"), applied unchanged, and only that exact tree can be committed. Do not edit any file: report a blocking defect as a changes verdict whose cannot_repair says the patch is fixed."}}
}
