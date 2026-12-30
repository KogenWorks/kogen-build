package build

import (
	"context"
	"os"
	"os/exec"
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

var (
	provenBranch = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	provenTree   = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

type ProvenCommit struct {
	Branch    string `json:"branch"`
	Tree      string `json:"tree"`
	Commit    string `json:"commit"`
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
		if f := strings.Fields(lines[at+1]); len(f) == 2 && provenBranch.MatchString(f[0]) && provenTree.MatchString(f[1]) {
			return &ProvenCommit{Branch: f[0], Tree: f[1]}, nil
		}
	}
	return nil, sys.Fail("intent", "proven_commit", "the kogen-commit block must hold one line, \"<branch> <root tree hash>\", and close with ```", 1)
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

func fetchProven(ctx context.Context, s *sys.Session, repo *git.Repo, start string, p *ProvenCommit) error {
	fetch := exec.CommandContext(ctx, "git", "fetch", "--quiet", "--no-tags", "origin", "refs/heads/"+p.Branch)
	fetch.Dir = repo.Dir
	env := s.Env
	if env == nil {
		env = os.Environ()
	}
	fetch.Env = append(git.CleanEnv(env), "GIT_TERMINAL_PROMPT=0")
	if out, err := fetch.CombinedOutput(); err != nil {
		return sys.Fail("environment", "proven_fetch", "cannot fetch "+p.Branch+" from origin: "+strings.TrimSpace(string(out)), 3)
	}
	out, err := repo.OK("rev-list", "--parents", "--max-count=1", "FETCH_HEAD")
	if err != nil {
		return err
	}
	ids := strings.Fields(out)
	if len(ids) != 2 || ids[1] != start {
		return sys.Fail("candidate", "proven_base", p.Branch+" is not one commit on "+start+"; rebase and prove it again", 1)
	}
	tree, err := repo.Resolve(ids[0] + "^{tree}")
	if err != nil {
		return err
	}
	if tree != p.Tree {
		return sys.Fail("candidate", "proven_tree", p.Branch+" holds tree "+tree+", not the named "+p.Tree, 1)
	}
	p.Commit = ids[0]
	return nil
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
	patch, err := b.repo.OK("diff", "--binary", "--full-index", "--no-renames", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", b.Start, p.Commit)
	if err != nil {
		return err
	}
	if patch != "" {
		file := filepath.Join(b.Run.Dir, "proven.patch")
		if err := os.WriteFile(file, []byte(patch), 0o600); err != nil {
			return err
		}
		if _, err := b.repo.OK("apply", "--whitespace=nowarn", file); err != nil {
			return sys.Fail("candidate", "proven_tree", "the proven commit does not apply to the checkout: "+err.Error(), 1)
		}
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	candidate, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return err
	}
	differs, err := changedBetween(b.repo, candidate, p.Commit, ".", ":(exclude)"+filepath.ToSlash(project.IntentDir(b.Slug)))
	if err != nil {
		return err
	}
	if len(differs) > 0 {
		return sys.Fail("candidate", "proven_tree", "the checkout does not hold the proven commit: "+strings.Join(differs[:min(20, len(differs))], ", "), 1)
	}
	p.Candidate = candidate
	b.Run.Event(map[string]any{"event": "proven_commit", "branch": p.Branch, "commit": p.Commit, "tree": p.Tree})
	return nil
}

func (b *Attempt) landProven(ctx context.Context) error {
	b.s.Puts("applying " + b.Proven.Branch + " " + short(b.Proven.Commit))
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
	return []any{map[string]any{"role": "user", "content": "The candidate is commit " + b.Proven.Commit +
		", applied unchanged, and only that exact tree can be committed. Do not edit any file: report a blocking defect as a changes verdict whose cannot_repair says the commit is fixed."}}
}
