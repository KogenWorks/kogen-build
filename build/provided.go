package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
)

const providedDir = "kogen-provided"

func providedFiles(repo *git.Repo, slug string) ([]string, error) {
	dir, err := repo.GitDir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, providedDir, slug+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sums map[string]string
	if err := json.Unmarshal(data, &sums); err != nil || sums == nil {
		return nil, providedRefusal("the list of provided files for " + slug + " is not an object of paths and SHA-256 sums")
	}
	root, err := os.OpenRoot(repo.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	paths := slices.Sorted(maps.Keys(sums))
	for _, p := range paths {
		if !providedPath(p) {
			return nil, providedRefusal(strconv.Quote(p) + " cannot be a provided file")
		}
		if !holdsProvided(root, p, sums[p]) {
			return nil, providedRefusal(p + " is missing or is not the provided file; fetch the files again")
		}
	}
	return paths, nil
}

func providedPath(p string) bool {
	if !filepath.IsLocal(p) || path.Clean(p) != p || p == "." || strings.ContainsRune(p, '\\') || strings.ContainsFunc(p, unicode.IsControl) {
		return false
	}
	return !slices.ContainsFunc(strings.Split(p, "/"), func(part string) bool {
		return strings.EqualFold(part, ".git") || strings.EqualFold(part, ".kogen")
	})
}

func holdsProvided(root *os.Root, p, sum string) bool {
	parts := strings.Split(p, "/")
	for n := range parts {
		info, err := root.Lstat(strings.Join(parts[:n+1], "/"))
		if err != nil || (n < len(parts)-1 && !info.IsDir()) || (n == len(parts)-1 && !info.Mode().IsRegular()) {
			return false
		}
	}
	data, err := root.ReadFile(p)
	got := sha256.Sum256(data)
	return err == nil && hex.EncodeToString(got[:]) == sum
}

func providedRefusal(detail string) error {
	return sys.Fail("environment", "provided_files", detail, 5)
}

func (b *Attempt) protectProvided(paths []string) {
	for _, p := range paths {
		if slices.Contains(b.Baseline, p) {
			continue
		}
		b.Baseline = append(b.Baseline, p)
		b.BaselineDigests[p] = fileDigest(b.Root, p)
		b.Provided = append(b.Provided, p)
	}
}
