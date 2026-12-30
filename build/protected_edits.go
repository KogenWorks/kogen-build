package build

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func (s *State) allowsEdit(p string) bool {
	if strings.HasPrefix(p, ".kogen/intents/") {
		return false
	}
	return slices.ContainsFunc(s.AllowedProtected, func(edit project.ProtectedEdit) bool { return edit.Path == p })
}

func (b *Attempt) builderProtected() []string {
	return slices.DeleteFunc(slices.Clone(b.Baseline), b.allowsEdit)
}

func startFileReader(repo *git.Repo, start string) project.StartFileReader {
	return func(rel string) ([]byte, fs.FileMode, bool, error) {
		side, err := historyBlob(repo, start, rel)
		if err != nil || side == nil {
			return nil, 0, false, err
		}
		mode := fs.FileMode(0o644)
		if side.mode == "100755" {
			mode = 0o755
		}
		return side.bytes, mode, true, nil
	}
}

func (s *State) verificationConfig() *project.Config {
	if !s.allowsEdit(project.ConfigPath) {
		return s.Config
	}
	if len(project.CheckProtectedEdits(s.Config, startFileReader(git.New(s.Root, nil), s.Start), s.Root, s.AllowedProtected)) > 0 {
		return s.Config
	}
	data, err := os.ReadFile(filepath.Join(s.Root, project.ConfigPath))
	if err != nil {
		return s.Config
	}
	cfg, err := project.ParseConfig(string(data), project.ConfigPath)
	if err != nil {
		return s.Config
	}
	cfg.Models = s.Config.Models
	return cfg
}

func (b *Attempt) aliasedAllowedPaths() ([]string, error) {
	var aliased []string
	for _, edit := range b.AllowedProtected {
		current := b.Root
		parts := strings.Split(edit.Path, "/")
		for i, part := range parts {
			current = filepath.Join(current, part)
			info, err := os.Lstat(current)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return nil, err
			}
			plain := info.IsDir()
			if i == len(parts)-1 {
				stat, ok := info.Sys().(*syscall.Stat_t)
				plain = info.Mode().IsRegular() && ok && stat.Nlink == 1
			}
			if !plain {
				aliased = append(aliased, edit.Path)
				break
			}
		}
	}
	return aliased, nil
}

func (b *Attempt) checkLandingProtectedEdits(tree string) (err error) {
	if len(b.AllowedProtected) == 0 {
		return nil
	}
	landing := sys.TmpPath("kogen-landing")
	defer func() { err = errors.Join(err, os.RemoveAll(landing)) }()
	if _, err := b.repo.Materialize(tree, landing); err != nil {
		return err
	}
	problems := project.CheckProtectedEdits(b.Config, startFileReader(b.repo, b.Start), landing, b.AllowedProtected)
	if len(problems) > 0 {
		return sys.Fail("candidate", "baseline_changed", "the landing tree fails protected edit integrity: "+strings.Join(problems, "; ")+"; nothing was committed", 1)
	}
	return nil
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
