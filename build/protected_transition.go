package build

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

// protectedTransition refers to the original files captured under the Build lock,
// before setup or any builder tools ran. The same origin serves all resumed runs.
type protectedTransition struct {
	Identity string                 `json:"identity"`
	Modes    map[string]os.FileMode `json:"modes"`
	Result   *project.Config        `json:"result,omitempty"`
}

type protectedReplacement struct {
	Path   string `json:"path"`
	Before []byte `json:"before"`
	After  []byte `json:"after"`
}

type protectedAuthority struct {
	root         string
	approval     project.Approval
	replacements map[string][]byte
	originals    map[string][]byte
}

func protectedRefusal(reason error) error {
	return sys.Fail("candidate", "baseline_changed", "exact protected replacement refused: "+reason.Error(), 1)
}

func (b *Attempt) originRoot() string {
	id := b.Run.ID
	if b.RootRun != nil {
		id = *b.RootRun
	}
	return filepath.Join(b.Root, ".kogen/local/runs", id, "protected-origin")
}

// Check the full path without following links. Reject even a hardlink to a file
// outside the proposal: writing through that identity is not a replacement of p alone.
func protectedMode(root, p string) (os.FileMode, error) {
	if !filepath.IsLocal(p) || filepath.ToSlash(filepath.Clean(p)) != p || strings.ContainsAny(p, "\\\x00") {
		return 0, fmt.Errorf("invalid protected path %q", p)
	}
	parts := strings.Split(p, "/")
	for i, part := range parts {
		if strings.EqualFold(part, ".git") {
			return 0, fmt.Errorf("invalid protected path %q", p)
		}
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if err != nil {
			return 0, err
		}
		if i == len(parts)-1 {
			if st, ok := info.Sys().(*syscall.Stat_t); info.Mode().IsRegular() && ok && st.Nlink == 1 {
				return info.Mode(), nil
			}
		} else if info.IsDir() {
			continue
		}
		return 0, fmt.Errorf("%q is not an exact regular file", p)
	}
	return 0, fmt.Errorf("invalid protected path %q", p)
}

func (b *Attempt) captureProtectedOrigin(a *project.Approval) error {
	if a.ProtectedDiffSHA256 == "" {
		return nil
	}
	// Check the actual receipt in its original checkout before making a private copy.
	if ref, err := project.ResolveApproval(b.Root, b.Slug, a); err != nil {
		return err
	} else if ref != nil && (ref.ContractSHA256 != a.SHA256 || !ref.Equal(b.SourceProvenance)) {
		return fmt.Errorf("the original source receipt does not bind the approval")
	}
	root := b.originRoot()
	if err := os.Mkdir(root, 0o700); err != nil {
		return err
	}
	if _, err := b.repo.OK("clone", "--quiet", "--shared", "--no-checkout", "--", b.Root, root); err != nil {
		return err
	}
	origin := git.New(root, nil)
	if err := os.WriteFile(filepath.Join(root, ".git/HEAD"), []byte(b.Start+"\n"), 0o600); err != nil {
		return err
	}
	// Keep the original Git membership, including uncommitted Intent inputs.
	tree, err := snapshotTree(b.repo, b.Start, nil)
	if err != nil {
		return err
	}
	if _, err := origin.OK("read-tree", tree); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, ".git/info/exclude"), []byte("/.kogen/local/\n"), 0o600); err != nil {
		return err
	}
	identity, err := fileIdentity(root)
	if err != nil {
		return err
	}
	t := &protectedTransition{Identity: identity, Modes: make(map[string]os.FileMode, len(b.Baseline))}
	for _, p := range b.Baseline {
		mode, err := protectedMode(b.Root, p)
		if err != nil {
			return err
		}
		if err := b.copyOriginFile(root, p, mode); err != nil {
			return err
		}
		t.Modes[p] = mode
	}
	for _, p := range []string{project.LocalModelsPath, project.LocalChecksPath} {
		if _, ok := t.Modes[p]; ok {
			continue
		}
		mode, err := protectedMode(b.Root, p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := b.copyOriginFile(root, p, mode); err != nil {
			return err
		}
	}
	if b.SourceProvenance != nil {
		p, err := filepath.Rel(b.Root, b.SourceProvenance.Path)
		if err != nil {
			return err
		}
		if err := b.copyOriginFile(root, p, 0o600); err != nil {
			return err
		}
	}
	b.ProtectedTransition = t
	return b.loadProtectedAuthority(a)
}

func (b *Attempt) copyOriginFile(root, p string, mode os.FileMode) error {
	data, err := os.ReadFile(filepath.Join(b.Root, p))
	if err != nil {
		return err
	}
	dest := filepath.Join(root, p)
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(dest, mode)
}

func (b *Attempt) loadProtectedAuthority(a *project.Approval) error {
	t := b.ProtectedTransition
	if (t == nil) != (a.ProtectedDiffSHA256 == "") {
		return fmt.Errorf("missing or unexpected original protected baseline")
	}
	if t == nil {
		return nil
	}
	root := b.originRoot()
	if err := t.checkOrigin(root); err != nil {
		return err
	}
	cfg, err := project.LoadConfig(root)
	if err != nil {
		return err
	}
	paths, err := project.Baseline(root, b.Slug, cfg)
	if err != nil {
		return err
	}
	if !slices.Equal(paths, b.projectBaseline()) || project.Hash(root, paths) != a.SHA256 || git.New(root, nil).Head() != b.Start || a.Base != b.Start {
		return fmt.Errorf("retained checkout does not match the original approval")
	}
	for _, p := range paths {
		mode, err := protectedMode(root, p)
		if err != nil || mode != t.Modes[p] || fileDigest(root, p) != b.BaselineDigests[p] {
			return fmt.Errorf("retained original changed at %q", p)
		}
	}
	intent, err := project.LoadIntent(root, b.Slug)
	if err != nil {
		return err
	}
	sidecar, err := intent.ProtectedDiff()
	if err != nil {
		return err
	}
	if sidecar == nil || sha(sidecar) != a.ProtectedDiffSHA256 {
		return fmt.Errorf("proposal bytes do not match the approval marker")
	}
	var rows []protectedReplacement
	if err := json.Unmarshal(sidecar, &rows); err != nil {
		return err
	}
	auth := &protectedAuthority{root: root, approval: *a, replacements: map[string][]byte{}, originals: map[string][]byte{}}
	for _, row := range rows {
		auth.replacements[row.Path] = row.After
		auth.originals[row.Path] = row.Before
	}
	// ResolveApproval uses an absolute path. Relocate only the pointer to the
	// byte-identical captured receipt, keeping the approved digests unchanged.
	if ref := project.SourceRefFromMap(a.SourceProvenance); ref != nil {
		if !ref.Equal(b.SourceProvenance) || ref.Path != project.SourcePath(b.Root, b.Slug) || ref.ContractSHA256 != a.SHA256 {
			return fmt.Errorf("original receipt does not match the approval")
		}
		ref.Path = project.SourcePath(root, b.Slug)
		if err := project.ValidateSource(ref); err != nil {
			return err
		}
		auth.approval.SourceProvenance = ref.Map()
	}
	b.protected = auth
	return nil
}

// Before the first whole-Intent verification, the builder may still be writing
// the replacements. The only permitted interim bytes are the original or exact
// approved bytes, and no other original guard may change.
func (b *Attempt) protectedIntact(requireExact bool) error {
	a := b.protected
	if err := b.headIntact(); err != nil {
		return err
	}
	if err := b.approvalIntact(); err != nil {
		return err
	}
	if err := project.ValidateSource(b.SourceProvenance); err != nil {
		return err
	}
	if err := b.ProtectedTransition.checkOrigin(a.root); err != nil {
		return err
	}
	if !slices.Contains(b.Baseline, project.LocalModelsPath) && fileDigest(b.Root, project.LocalModelsPath) != b.BaselineDigests[project.LocalModelsPath] {
		return fmt.Errorf("the local model lineup changed")
	}
	exact := true
	for _, p := range b.Baseline {
		if b.retiredDeletion(p) {
			continue
		}
		mode, err := protectedMode(b.Root, p)
		if err != nil || mode != b.ProtectedTransition.Modes[p] {
			return fmt.Errorf("protected path or mode changed at %q", p)
		}
		if om, err := protectedMode(a.root, p); err != nil || om != mode {
			return fmt.Errorf("retained original mode or identity changed at %q", p)
		}
		got := fileDigest(b.Root, p)
		if after, ok := a.replacements[p]; ok {
			if got == sha(after) {
				continue
			}
			exact = false
		}
		if got != b.BaselineDigests[p] {
			return fmt.Errorf("unexpected protected bytes at %q", p)
		}
	}
	added, err := b.addedProtectedPaths()
	if err != nil {
		return err
	}
	if len(added) != 0 {
		return fmt.Errorf("new protected paths: %s", strings.Join(added, ", "))
	}
	if !requireExact && !exact {
		return nil
	}
	return a.approval.ValidateProtectedCandidate(a.root, b.Slug, b.Root)
}

// Keep original protect rules and ordinary new-file guards. If the Intent itself
// is replaced, its new Acceptance declarations are not baseline authority.
func (b *Attempt) addedProtectedPaths() ([]string, error) {
	cfg := *b.Config
	paths, err := project.Protected(b.Root, &cfg)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(filepath.Join(b.Root, project.ModelsPath)); err == nil || !os.IsNotExist(err) {
		paths = append(paths, project.ModelsPath)
	}
	err = filepath.WalkDir(filepath.Join(b.Root, project.IntentDir(b.Slug)), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, filepath.ToSlash(strings.TrimPrefix(path, b.Root+string(os.PathSeparator))))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, changed := b.protected.replacements[project.IntentMDPath(b.Slug)]; !changed {
		intent, err := project.LoadIntent(b.Root, b.Slug)
		if err != nil {
			return nil, err
		}
		paths = append(paths, intent.Acceptance...)
	}
	return slices.DeleteFunc(paths, func(p string) bool { return slices.Contains(b.Baseline, p) }), nil
}

func (t *protectedTransition) checkOrigin(root string) error {
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("retained checkout is not a directory")
	}
	if identity, err := fileIdentity(root); err != nil || identity != t.Identity {
		return fmt.Errorf("retained checkout identity changed")
	}
	return nil
}

func (s *State) verificationConfig() *project.Config {
	if t := s.ProtectedTransition; t != nil && t.Result != nil {
		return t.Result
	}
	return s.Config
}

func (b *Attempt) resultingConfig() (*project.Config, error) {
	if err := b.protectedIntact(true); err != nil {
		return nil, protectedRefusal(err)
	}
	if data, replaced := b.protected.replacements[project.ConfigPath]; replaced {
		// Use the approved command definitions, not a local override from the candidate.
		return project.ParseConfig(string(data), project.ConfigPath)
	}
	return b.Config, nil
}

// Git must carry the approved replacements verbatim and leave every other
// original guard unchanged, even if attributes, filters or ignore rules change.
func (b *Attempt) protectedTree(tree string) error {
	changed, err := b.repo.Changed(b.StartTree, tree)
	if err != nil {
		return err
	}
	for _, p := range changed {
		if _, ok := b.protected.replacements[p]; !ok && slices.Contains(b.Baseline, p) && !b.retiredDeletion(p) {
			return fmt.Errorf("landing tree changes unrelated protected path %q", p)
		}
	}
	entries, err := b.repo.TreeEntries(tree)
	if err != nil {
		return err
	}
	found := 0
	for _, entry := range entries {
		after, ok := b.protected.replacements[entry.Path]
		if !ok {
			continue
		}
		mode := "100644"
		if b.ProtectedTransition.Modes[entry.Path]&0o100 != 0 {
			mode = "100755"
		}
		if entry.Mode != mode || entry.Type != "blob" {
			return fmt.Errorf("landing tree does not contain original mode at %q", entry.Path)
		}
		data, err := b.repo.OK("cat-file", "blob", entry.Object)
		if err != nil {
			return err
		}
		if data != string(after) {
			return fmt.Errorf("landing tree does not contain exact replacement at %q", entry.Path)
		}
		found++
	}
	if found != len(b.protected.replacements) {
		return fmt.Errorf("landing tree omits a protected replacement")
	}
	return nil
}

func (b *Attempt) applyProtectedReplacements() error {
	if b.protected == nil {
		return nil
	}
	for p, after := range b.protected.replacements {
		if err := os.WriteFile(filepath.Join(b.Root, p), after, 0); err != nil {
			return err
		}
	}
	return b.BaselineIntact()
}

func (b *Attempt) builderProtected() []string {
	if b.protected == nil {
		return b.Baseline
	}
	return slices.DeleteFunc(slices.Clone(b.Baseline), func(p string) bool {
		_, ok := b.protected.replacements[p]
		return ok
	})
}

// indexStagesOnly is whether every entry the Build's run changed in the index is, in the
// index, exactly what the candidate tree holds there: staging the candidate's own files or
// removals is not a foreign change, and the commit replaces the index with that tree anyway.
func (b *Attempt) indexStagesOnly(tree string) bool {
	original, err := b.indexTree(filepath.Join(b.Run.Dir, "index-at-start"))
	if err != nil {
		return false
	}
	current, err := b.indexTree(b.GitIndex)
	if err != nil {
		return false
	}
	changed, err := b.repo.Changed(original, current)
	if err != nil {
		return false
	}
	for _, p := range changed {
		staged, err := b.repo.OK("ls-tree", current, "--", p)
		if err != nil {
			return false
		}
		want, err := b.repo.OK("ls-tree", tree, "--", p)
		if err != nil || staged != want {
			return false
		}
	}
	return true
}

func (b *Attempt) indexTree(path string) (string, error) {
	data, err := readBounded(path)
	if err != nil {
		return "", err
	}
	copied := sys.TmpPath("kogen-index")
	defer os.Remove(copied)
	if err := os.WriteFile(copied, data, 0o600); err != nil {
		return "", err
	}
	out, err := b.repo.OKEnv([]string{"GIT_INDEX_FILE=" + copied}, "write-tree")
	return strings.TrimSpace(out), err
}
