package consumes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
)

// kogen-build materializes a tree on its start commit in a scratch folder outside the
// checkout: the copy holds the tree's files, not the checkout's later or ignored ones.
func TestMaterializeOnBaseHoldsTheTreeAlone(t *testing.T) {
	var _ func(*git.Repo, string, string, string) (*git.Materialized, error) = (*git.Repo).MaterializeOnBase

	f := newRepo(t)
	f.write(t, ".gitignore", "ignored.log\n")
	f.git(t, "add", ".")
	f.git(t, "commit", "-qm", "ignore")
	start := f.head(t)
	repo := git.New(f.Dir, os.Environ())
	f.write(t, "approved.txt", "approved\n")
	tree, err := repo.Tree(start, nil)
	check(t, err)
	f.write(t, "README.md", "edited later\n")
	f.write(t, "ignored.log", "build output\n")

	dir := filepath.Join(t.TempDir(), "copy")
	_, err = repo.MaterializeOnBase(start, tree, dir)
	check(t, err)
	equal(t, "git.Repo.MaterializeOnBase README.md", readFile(t, filepath.Join(dir, "README.md")), "readme\n")
	equal(t, "git.Repo.MaterializeOnBase approved.txt", readFile(t, filepath.Join(dir, "approved.txt")), "approved\n")
	if _, err := os.Stat(filepath.Join(dir, "ignored.log")); !os.IsNotExist(err) {
		t.Errorf("git.Repo.MaterializeOnBase holds an ignored file of the checkout: %v", err)
	}
}
