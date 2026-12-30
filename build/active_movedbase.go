package build

import "github.com/KogenAI/kogen-loop/sys"

// rebaseActive replays the checkout's candidate onto the current destination and invalidates
// the old verification. The normal route then verifies and reviews the resulting tree again.
func (b *Attempt) rebaseActive() error {
	if err := b.provenBaseMoved(); err != nil {
		return err
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	if err := b.approvalIntact(); err != nil {
		return err
	}
	if b.callerIndexMoved {
		if moved := b.headIntact(); moved != nil {
			return moved
		}
	}
	if err := b.indexIntact(); err != nil {
		if err.Error() == "the staged index changed" {
			if moved := b.headIntact(); moved != nil {
				return moved
			}
		}
		return err
	}
	old, dest := b.Start, b.repo.Head()
	candidate, err := snapshotTree(b.repo, old, b.Excluded)
	if err != nil {
		return err
	}
	rebased, ok := cleanReplayTree(b.repo, nil, old, dest, candidate)
	if !ok {
		return sys.Fail("candidate", "rebase_conflict", "candidate replay onto the moved base has a conflict; nothing was committed", 1)
	}
	if err := b.checkMovedReplay(candidate, rebased); err != nil {
		return err
	}
	if b.repo.Head() != dest {
		return b.headIntact()
	}
	if _, err := b.repo.RestoreTree(candidate, rebased); err != nil {
		return err
	}
	tree, err := snapshotTree(b.repo, dest, b.Excluded)
	if err != nil {
		return err
	}
	if tree != rebased {
		return sys.Fail("candidate", "rebase_changed", "replayed checkout differs from the rebased tree; nothing was committed", 1)
	}
	b.Start = dest
	b.StartTree, err = b.repo.Resolve(dest + "^{tree}")
	if err != nil {
		return err
	}
	b.LastPass = nil
	b.CheckResults = nil
	b.CheckBaselineTimes = nil
	b.freshCorrection = true
	b.activeRebase = true
	b.Run.Event(map[string]any{"event": "moved_base", "old_start": old, "destination": dest, "rebased_tree": rebased})
	return b.Track()
}
