package build

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func shapedSpecFiles(repo *git.Repo, intent *project.Intent, approval *project.Approval) ([]string, error) {
	namedSpec := func(p string) bool { return isSpecFile(p) && strings.Contains(intent.Text, p) }
	approved, entries, err := approvedCheckout(repo, intent.Slug, approval)
	if err != nil {
		return nil, err
	}
	if approved == "" {
		changed, err := repo.ChangedPaths()
		if err != nil {
			return nil, err
		}
		return nil, refuseSpecDrift(intent.Slug, slices.DeleteFunc(changed, func(p string) bool { return !namedSpec(p) }))
	}
	differing, err := repo.Changed(approval.Base, approved)
	if err != nil {
		return nil, err
	}
	shaped := slices.DeleteFunc(differing, func(p string) bool {
		return !namedSpec(p) || !slices.ContainsFunc(entries, func(e git.TreeEntry) bool {
			return e.Path == p && (e.Mode == "100644" || e.Mode == "100755")
		})
	})
	if len(shaped) == 0 {
		return nil, nil
	}
	current, err := snapshotTree(repo, approval.Base, nil)
	if err != nil {
		return nil, err
	}
	drift, err := repo.Changed(approved, current)
	if err != nil {
		return nil, err
	}
	return shaped, refuseSpecDrift(intent.Slug, slices.DeleteFunc(drift, func(p string) bool { return !slices.Contains(shaped, p) }))
}

func approvedCheckout(repo *git.Repo, slug string, approval *project.Approval) (string, []git.TreeEntry, error) {
	recordPath := filepath.Join(repo.Dir, ".kogen/local/readiness", slug+".json")
	recordInfo, err := os.Stat(recordPath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	approvalInfo, err := os.Stat(project.ApprovalPath(repo.Dir, slug))
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(recordPath)
	if err != nil {
		return "", nil, err
	}
	var record struct {
		SHA256        string `json:"sha256"`
		Head          string `json:"head"`
		CandidateTree string `json:"candidate_tree"`
	}
	if json.Unmarshal(data, &record) != nil || record.SHA256 != approval.SHA256 || record.Head != approval.Base ||
		!objectID(record.CandidateTree) || recordInfo.ModTime().After(approvalInfo.ModTime()) {
		return "", nil, nil
	}
	entries, err := repo.TreeEntries(record.CandidateTree)
	if err != nil {
		return "", nil, nil
	}
	return record.CandidateTree, entries, nil
}

func isSpecFile(p string) bool {
	switch path.Dir(p) {
	case livingModelsDir:
		return path.Ext(p) == ".qnt"
	case "spec/features":
		return path.Ext(p) == ".feature"
	}
	return false
}

func refuseSpecDrift(slug string, drift []string) error {
	if len(drift) == 0 {
		return nil
	}
	return sys.Fail("intent", "changed_since_approval",
		strings.Join(drift, ", ")+" changed after approval or has no record of the approved bytes; review it again with kogen intent approve "+slug, 1)
}
