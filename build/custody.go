package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/KogenAI/kogen-coordinator/git"
)

// IntentCustody is the outstanding native Build custody of an Intent: the exact native Build
// ID that owns it and a supported next action. The empty value with a nil error is a clear.
type IntentCustody struct {
	RunID  string
	Action string
}

// InspectIntentCustody reports whether the Intent slug has outstanding native Build custody in
// the already-resolved checkout root, from the persisted Build records alone: the run
// directories under .kogen/local/runs, their checkpoints decoded by the native checkpoint
// decoding, their result.json and facts records, the recovery receipts and read-only Git
// queries in env. It is the read the Shaping callers make while they hold the ordinary
// exclusive Build lock: it takes no lock of its own, writes nothing, runs no Build and
// contacts no provider. A relevant record that is not valid is an error, never a clear; a
// valid relevant run is released only by landed-commit or recovery proof of itself or a
// descendant through the checkpoint parent links. Any other valid relevant run is
// outstanding and names its own ID with the next action `inspect`.
func InspectIntentCustody(root, slug string, env []string) (IntentCustody, error) {
	runsDir := filepath.Join(root, ".kogen/local/runs")
	entries, err := os.ReadDir(runsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return IntentCustody{}, nil
	}
	if err != nil {
		return IntentCustody{}, err
	}
	identity, err := fileIdentity(root)
	if err != nil {
		return IntentCustody{}, err
	}
	repo := git.New(root, env).Observing()
	valid := map[string]*Loaded{}
	var relevant []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		dir := filepath.Join(runsDir, id)
		var loaded *Loaded
		if raw, err := readBounded(filepath.Join(dir, "checkpoint.json")); err == nil {
			loaded, _ = decodeCheckpoint(raw)
		}
		if loaded != nil && custodyRecordValid(root, identity, dir, id, loaded) {
			if loaded.State.Slug != slug {
				// A valid record of another slug is unrelated.
				continue
			}
			valid[id] = loaded
			relevant = append(relevant, id)
			continue
		}
		// A decoded checkpoint naming the requested slug is relevant even when another
		// identity or its facts disagree. Otherwise only facts naming another slug
		// can establish that an invalid record is unrelated.
		if s, ok := custodyRecordSlug(filepath.Join(root, ".kogen/local/facts", id+".json")); (loaded == nil || loaded.State.Slug != slug) && ok && s != "" && s != slug {
			continue
		}
		return IntentCustody{}, fmt.Errorf("Build %s: unreadable, absent or changed run record in %s; inspect the checkpoint and checkout", id, dir)
	}
	// A proved landed or recovered run releases itself and its ancestors through the
	// checkpoint parent links only; a separate unresolved run keeps its own ID.
	released := map[string]bool{}
	for _, loaded := range valid {
		st := loaded.State
		if !custodyLanded(repo, st) && !custodyRecovered(root, loaded) {
			continue
		}
		for cur := st; cur != nil && !released[cur.Run.ID]; {
			released[cur.Run.ID] = true
			if cur.Parent == nil {
				break
			}
			if parent := valid[*cur.Parent]; parent != nil {
				cur = parent.State
			} else {
				cur = nil
			}
		}
	}
	for _, id := range relevant {
		if !released[id] {
			return IntentCustody{RunID: id, Action: "inspect"}, nil
		}
	}
	return IntentCustody{}, nil
}

// custodyRecordSlug reads the slug a facts or result record names, when it is readable and
// names one.
func custodyRecordSlug(path string) (string, bool) {
	raw, err := readBounded(path)
	if err != nil {
		return "", false
	}
	v, err := decodeJSONNumbers(raw)
	if err != nil {
		return "", false
	}
	m, _ := v.(map[string]any)
	s, ok := m["slug"].(string)
	return s, ok
}

// custodyRecordValid is whether a decoded checkpoint is a valid record of the run directory
// it was read from: its run id and directory are that directory, its root and checkout
// identity are this checkout, and its slug agrees with its result.json and facts record
// where those are readable.
func custodyRecordValid(root, identity, dir, id string, loaded *Loaded) bool {
	st := loaded.State
	if st.Run.ID != id || st.Run.Dir != dir || st.Root != root || loaded.Doc.Identity != identity {
		return false
	}
	for _, path := range []string{
		filepath.Join(dir, "result.json"),
		filepath.Join(root, ".kogen/local/facts", id+".json"),
	} {
		if _, err := readBounded(path); err != nil {
			continue
		}
		if s, ok := custodyRecordSlug(path); !ok || s != st.Slug {
			return false
		}
	}
	return true
}

// custodyLanded is whether a valid record is a landed run with the landed-commit provenance
// the resume preflight demands and a landed or already-present outcome: the commit exists
// and is an ancestor of or equal to HEAD, its parent is the run's start commit (or it is the
// already-present form), its tree equals the last green pass tree and the last review tree
// equals it.
func custodyLanded(repo *git.Repo, st *State) bool {
	c := st.Continuation
	if c.Stage != StageLanded {
		return false
	}
	if outcome := runOutcome(repo.Dir, st.Run.ID); outcome != "landed" && outcome != "already_present" {
		return false
	}
	commit, err := repo.Resolve(c.Commit)
	if err != nil {
		return false
	}
	head := repo.Head()
	if head == "" {
		return false
	}
	res, err := repo.Run("merge-base", "--is-ancestor", commit, head)
	if err != nil || res.Status != 0 {
		return false
	}
	parent, err1 := repo.Resolve(commit + "^")
	if c.AlreadyPresent && c.Commit == st.Start {
		parent, err1 = st.Start, nil
	}
	tree, err2 := repo.Resolve(commit + "^{tree}")
	commitTree, err3 := treeWithoutIntentDir(repo, st.LastPass.Tree, st.Slug)
	return err1 == nil && err2 == nil && err3 == nil && parent == st.Start && tree == commitTree &&
		st.LastReview.Tree == st.LastPass.Tree && st.LastPass.Green
}

// custodyRecovered is whether a run has a recovery receipt for its exact native run id whose
// state is cleaned and whose archive manifest exists, hashes to the receipt's manifest_sha256
// and binds the same run: the Build, slug, project, start commit and tree, candidate tree and
// approved contract the native Recover recorded. A receipt or manifest naming another Build
// is not proof for this one.
func custodyRecovered(root string, loaded *Loaded) bool {
	st := loaded.State
	id := st.Run.ID
	raw, err := readBounded(filepath.Join(root, ".kogen/local/recoveries", id+".json"))
	if err != nil {
		return false
	}
	v, err := decodeJSONNumbers(raw)
	if err != nil {
		return false
	}
	m, _ := v.(map[string]any)
	if m["build"] != id || m["state"] != "cleaned" {
		return false
	}
	archive, _ := m["archive"].(string)
	hash, _ := m["manifest_sha256"].(string)
	if archive == "" || hash == "" {
		return false
	}
	data, err := readBounded(filepath.Join(archive, "manifest.json"))
	if err != nil || sha(data) != hash {
		return false
	}
	mv, err := decodeJSONNumbers(data)
	if err != nil {
		return false
	}
	manifest, _ := mv.(map[string]any)
	approval, err := decodeBase64(loaded.Doc.Approval)
	if err != nil {
		return false
	}
	var contract struct {
		SHA256 string `json:"sha256"`
	}
	if json.Unmarshal(approval, &contract) != nil {
		return false
	}
	return manifest["build"] == id && manifest["slug"] == st.Slug && manifest["project"] == root &&
		manifest["start_head"] == st.Start && manifest["start_tree"] == st.StartTree &&
		manifest["candidate_tree"] == loaded.Doc.Candidate && manifest["contract_sha256"] == contract.SHA256
}
