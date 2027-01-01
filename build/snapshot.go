package build

import (
	"os"
	"strings"
	"sync"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
)

// seedIndexes keeps, for a start tree of a repository, the index file `git read-tree` made of it.
type seedIndexes struct {
	mu    sync.Mutex
	files map[string][]byte
}

var seeds seedIndexes

// seedIndexLimit bounds what seeds keeps: a Build works on one start tree, so a few suffice.
const seedIndexLimit = 32

// snapshotTree is git.Repo.Tree: the tree of start's files with every other file of the work
// tree not ignored, except the excluded paths, built in a private index so that the user's
// index is untouched. The index it starts from is the one `git read-tree start` writes; that
// index is a file that depends only on start, so the Build reads it once and writes a copy of
// it for each later snapshot, which saves one Git process in each of the many a Build takes.
func snapshotTree(repo *git.Repo, start string, excluded []string) (string, error) {
	return snapshotTreeEnv(repo, start, excluded, nil)
}

func snapshotTreeEnv(repo *git.Repo, start string, excluded, extra []string) (string, error) {
	if !objectID(start) {
		// Do not cache mutable names. Resolve an observational snapshot so even its
		// temporary objects stay private; ordinary callers keep Tree's validation.
		if len(extra) == 0 {
			return repo.Tree(start, excluded)
		}
		resolved, err := repo.Resolve(start)
		if err != nil {
			return "", err
		}
		start = resolved
	}
	index := sys.TmpPath("kogen-index")
	defer os.Remove(index)
	env := append(append([]string{}, extra...), "GIT_INDEX_FILE="+index)
	key := repo.Dir + "\x00" + start
	seeds.mu.Lock()
	seed, ok := seeds.files[key]
	seeds.mu.Unlock()
	if ok && os.WriteFile(index, seed, 0o600) == nil {
		return addAndWrite(repo, env, excluded)
	}
	if _, err := repo.OKEnv(env, "read-tree", start); err != nil {
		return "", err
	}
	if data, err := os.ReadFile(index); err == nil {
		seeds.mu.Lock()
		if seeds.files == nil || len(seeds.files) >= seedIndexLimit {
			seeds.files = map[string][]byte{}
		}
		seeds.files[key] = data
		seeds.mu.Unlock()
	}
	return addAndWrite(repo, env, excluded)
}

func addAndWrite(repo *git.Repo, env []string, excluded []string) (string, error) {
	add := []string{"add", "-A", "--", "."}
	for _, p := range excluded {
		add = append(add, ":(exclude,literal)"+p)
	}
	if _, err := repo.OKEnv(env, add...); err != nil {
		return "", err
	}
	out, err := repo.OKEnv(env, "write-tree")
	return strings.TrimSpace(out), err
}

func treeWithoutIntentDir(repo *git.Repo, tree, slug string) (string, error) {
	return treeWithoutIntentDirEnv(repo, tree, slug, nil)
}

func treeWithoutIntentDirEnv(repo *git.Repo, tree, slug string, extra []string) (string, error) {
	index := sys.TmpPath("kogen-index")
	defer os.Remove(index)
	env := append(append([]string{}, extra...), "GIT_INDEX_FILE="+index)
	if _, err := repo.OKEnv(env, "read-tree", tree); err != nil {
		return "", err
	}
	if _, err := repo.OKEnv(env, "rm", "-r", "--cached", "--ignore-unmatch", "--", ".kogen/intents/"+slug); err != nil {
		return "", err
	}
	out, err := repo.OKEnv(env, "write-tree")
	return strings.TrimSpace(out), err
}

func startWithIntentDirOf(repo *git.Repo, start, candidate, slug string) (string, error) {
	dir := ".kogen/intents/" + slug
	entry, err := repo.OK("ls-tree", "--object-only", candidate, "--", dir)
	if err != nil {
		return "", err
	}
	base, err := treeWithoutIntentDir(repo, start, slug)
	if err != nil || strings.TrimSpace(entry) == "" {
		return base, err
	}
	index := sys.TmpPath("kogen-index")
	defer os.Remove(index)
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := repo.OKEnv(env, "read-tree", base); err != nil {
		return "", err
	}
	if _, err := repo.OKEnv(env, "read-tree", "--prefix="+dir+"/", strings.TrimSpace(entry)); err != nil {
		return "", err
	}
	out, err := repo.OKEnv(env, "write-tree")
	return strings.TrimSpace(out), err
}

// objectID reports whether s is a full object name, which names the same tree for good.
func objectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}
