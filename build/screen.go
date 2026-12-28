package build

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// A screen Build is a Build whose approved Intent has a kogen-design-reference block and whose
// start commit holds an executable scripts/screen. Its builder looks at the screen through that
// script only, so what judges the builder is protected and the acceptance is shown not to pass
// already on the start commit.

const screenScript = "scripts/screen"

const screenBlock = `# Looking at the screen
The lines below build the app, show the screen and write the capture and a side-by-side with the approved picture. That is the only way you run the app: run no acceptance scenario, no UI test, no simulator command and no full test suite yourself. The acceptance, the checks and the review run after you finish, and their failures come back to you.
`

// screenBuild is what a screen Build decides once, when it starts, and keeps in its checkpoint.
type screenBuild struct {
	// Out is the output folder of the script lines, outside the checkout.
	Out string `json:"out"`
	// Protected are the files of the start commit this Build added to the protected baseline.
	// Neither the approval digest nor the project's baseline lists them.
	Protected []string `json:"protected,omitempty"`
	// Retired are those of Protected that the approved Intent retires: they may be deleted.
	Retired []string `json:"retired,omitempty"`
	// OwedStart and OwedTree are the start commit, and its tree with the Intent's approved
	// files, while the acceptance still has to run on them.
	OwedStart string `json:"owed_start,omitempty"`
	OwedTree  string `json:"owed_tree,omitempty"`
}

// screenReferences are the design references a screen Build writes a script line for.
func screenReferences(text string) []designReference {
	return slices.DeleteFunc(designReferences(text), func(r designReference) bool { return r.Capture == "" })
}

// openScreen decides at the start of a Build whether it is a screen Build and, if so, prepares
// it: the output folder, the added protection and whether a run on the start commit is owed.
// It runs before setup and the builder, on the checkout the approval describes.
func (b *Attempt) openScreen() error {
	if len(screenReferences(b.IntentText)) == 0 {
		return nil
	}
	entry, err := b.repo.OK("ls-tree", b.Start, "--", screenScript)
	if err != nil || !strings.HasPrefix(entry, "100755 blob ") {
		return err
	}
	out, err := os.MkdirTemp("", "kogen-screen-")
	if err != nil {
		return err
	}
	b.Screen = &screenBuild{Out: out}
	if err := b.protectScreenFiles(); err != nil {
		return err
	}
	if scenarios, ok := expectedScenarios(&b.State); !ok || len(scenarios) == 0 || b.Config.Acceptance == nil {
		return nil
	}
	// The approval records scenario results through its cached readiness evidence.
	if ready := b.readiness().Cached(b.s, b.Slug); ready == nil || len(ready.Scenarios) == 0 {
		b.Screen.OwedStart, b.Screen.OwedTree = b.Start, b.StartTree
	}
	return nil
}

// protectScreenFiles adds the start commit's files under features/ and scripts/screen to the
// protected baseline, unless the Intent's Acceptance list names a file of the steps folder.
func (b *Attempt) protectScreenFiles() error {
	if a := b.Config.Acceptance; a != nil && a.StepsDir != "" &&
		slices.ContainsFunc(b.intent.Acceptance, func(p string) bool { return strings.HasPrefix(p, a.StepsDir+"/") }) {
		return nil
	}
	listing, err := b.repo.OK("ls-tree", "-r", "-z", b.Start, "--", "features/", screenScript)
	if err != nil {
		return err
	}
	owners, files, _ := retirementSentences(b.IntentText)
	var slugs []string
	if len(owners) > 0 {
		intents, err := b.repo.OK("ls-tree", "-r", "--name-only", "-z", b.Start, "--", ".kogen/intents")
		if err != nil {
			return err
		}
		slugs = intentSlugs(strings.Split(intents, "\x00"))
	}
	for _, entry := range strings.Split(listing, "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		// A submodule is not a file; a path the baseline lists is already protected.
		if !ok || !strings.Contains(meta, " blob ") || slices.Contains(b.Baseline, p) {
			continue
		}
		b.Baseline = append(b.Baseline, p)
		b.BaselineDigests[p] = fileDigest(b.Root, p)
		b.Screen.Protected = append(b.Screen.Protected, p)
		if files[p] || owners[historicalOwner(slugs, b.Slug, p)] {
			b.Screen.Retired = append(b.Screen.Retired, p)
		}
	}
	return nil
}

// projectBaseline is the recorded baseline as far as the project's baseline lists it: without
// the files a screen Build added.
func (s *State) projectBaseline() []string {
	added := s.Provided
	if s.Screen != nil {
		added = slices.Concat(s.Screen.Protected, s.Provided)
	}
	if len(added) == 0 {
		return s.Baseline
	}
	return slices.DeleteFunc(slices.Clone(s.Baseline), func(p string) bool { return slices.Contains(added, p) })
}

// retiredDeletion is whether p is a protected file of a screen Build that the approved Intent
// retires and that is gone: the one change such a file may have.
func (s *State) retiredDeletion(p string) bool {
	if s.Screen == nil || !slices.Contains(s.Screen.Retired, p) {
		return false
	}
	_, err := os.Lstat(filepath.Join(s.Root, p))
	return errors.Is(err, os.ErrNotExist)
}

// baselineFileChanged is whether the baseline file p under root is no longer as recorded.
func (s *State) baselineFileChanged(root, p string) bool {
	return fileDigest(root, p) != s.BaselineDigests[p] && !s.retiredDeletion(p)
}

// validScreen is the checkpoint check of a screen Build's record.
func validScreen(s *State) bool {
	x := s.Screen
	if x == nil {
		return true
	}
	outside := func(in []string) func(string) bool {
		return func(p string) bool { return !slices.Contains(in, p) }
	}
	return filepath.IsAbs(x.Out) && (x.OwedStart == "") == (x.OwedTree == "") &&
		!slices.ContainsFunc(x.Protected, outside(s.Baseline)) && !slices.ContainsFunc(x.Retired, outside(x.Protected))
}

// screenSection is what a screen Build's opening message holds in place of the acceptance line:
// the block and one script line for each design reference. Every conversation of the Build names
// the same output folder, which exists when it does.
func (b *Attempt) screenSection() (string, error) {
	if err := os.MkdirAll(b.Screen.Out, 0o700); err != nil {
		return "", err
	}
	var text strings.Builder
	text.WriteString("\n" + screenBlock)
	for _, r := range screenReferences(b.IntentText) {
		fmt.Fprintf(&text, "%s %s %s %s\n", screenScript, strings.TrimSuffix(r.Capture, ".png"), b.citedPath(r.File), b.Screen.Out)
	}
	text.WriteString("\n")
	return text.String(), nil
}

// runStartAcceptance runs the acceptance a screen Build still owes on its start commit and
// records it. It stops the Build when every scenario passes there; a failing or unrunnable
// scenario lets the Build continue, and it does not run again.
func (b *Attempt) runStartAcceptance(ctx context.Context) error {
	x := b.Screen
	if x == nil || x.OwedStart == "" {
		return nil
	}
	b.s.Progress(b.phaseProgress("kogen: running the acceptance on the start commit"))
	acc, err := b.acceptanceOn(ctx, x.OwedStart, x.OwedTree)
	rows := []map[string]any{}
	var passed []string
	for _, s := range acc.Scenarios {
		rows = append(rows, map[string]any{"name": s.Name, "result": s.Status})
		if s.Status == "passed" {
			passed = append(passed, s.Name)
		}
	}
	event := map[string]any{"event": "start_acceptance", "start": x.OwedStart, "scenarios": rows}
	if err != nil {
		why := err.Error()
		if e, ok := sys.AsError(err); ok {
			why = strings.Join(append([]string{why}, e.Lines...), "\n")
		}
		event["not_run"] = verify.Cap(why)
	} else if len(acc.Problems) > 0 {
		event["problems"] = verify.Cap(strings.Join(acc.Problems, "\n"))
	}
	b.Run.Event(event)
	if stop := b.s.Err(); stop != nil {
		return stop
	}
	if stop := ctx.Err(); stop != nil {
		return stop
	}
	if err == nil && len(passed) > 0 && len(passed) == len(acc.Scenarios) {
		e := sys.Fail("candidate", "acceptance_passes_on_base", "every scenario already passes on the start commit "+
			short(x.OwedStart)+", so the acceptance does not show this change; nothing was committed", 1)
		for _, name := range passed {
			e.Lines = append(e.Lines, "scenario: "+name)
		}
		return e
	}
	x.OwedStart, x.OwedTree = "", ""
	return b.Save(b.Continuation)
}

// acceptanceOn runs the configured setup and the Intent's acceptance in a scratch copy, outside
// the checkout, of tree on the commit start. It holds nothing else of the checkout.
func (b *Attempt) acceptanceOn(ctx context.Context, start, tree string) (acc verify.Acceptance, err error) {
	dir, err := os.MkdirTemp("", "kogen-start-")
	if err != nil {
		return acc, err
	}
	defer os.RemoveAll(dir)
	scratch := filepath.Join(dir, "checkout")
	if _, err := b.repo.MaterializeOnBase(start, tree, scratch); err != nil {
		return acc, err
	}
	ready := &verify.Readiness{Root: b.Root, Repo: b.repo, Config: b.Config, Tools: b.deps.Tools}
	if err := ready.Setup(ctx, b.s, scratch, false); err != nil {
		return acc, err
	}
	if a := b.Config.Acceptance; a.TimeoutExplicit && a.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, a.Timeout)
		defer cancel()
	}
	return verify.RunAcceptance(ctx, b.s, scratch, b.deps.Tools, b.Slug, b.Config.Acceptance.Run,
		filepath.Join(dir, "report", "report.ndjson"), nil, nil)
}
