package build

import (
	"os"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

func (b *Attempt) hostLedgerPath(key string) string {
	return verify.HostCheckLedgerPath(b.s.Getenv("HOME"), b.Root, key)
}

func (b *Attempt) cacheHostKey(tree string, key func(string) string) {
	if b.hostKeys.cache == nil {
		b.hostKeys.cache = map[string]func(string) string{}
	}
	b.hostKeys.cache[tree] = key
	b.hostKeys.tree, b.hostKeys.key = tree, key
}

func (b *Attempt) hostKeyer(tree string) func(command string) string {
	if tree == "" || b.s.Getenv("KOGEN_BASELINE_REUSE") == "off" || b.reuseShadowOff() {
		return func(string) string { return "" }
	}
	if b.hostKeys.tree != tree {
		if key, ok := b.hostKeys.cache[tree]; ok {
			b.hostKeys.tree, b.hostKeys.key = tree, key
		} else {
			b.cacheHostKey(tree, newReuseSnapshot(b.s, b.deps.Tools, tree, b.Root).Key)
		}
	}
	return b.hostKeys.key
}

func (b *Attempt) hostLedgerFind(c project.Check, tree, environment, snapshot string) (checkResult, bool) {
	r, ok := verify.HostCheckLedgerFind(b.s.Getenv("HOME"), b.Root, c, tree, environment, snapshot)
	if !ok {
		return checkResult{}, false
	}
	return checkResult{
		Name:        r.Name,
		Command:     r.Command,
		Tree:        r.Tree,
		Environment: r.Environment,
		Key:         r.Key,
		Output:      r.Output,
	}, true
}

func (b *Attempt) hostLedgerWrite(r checkResult, snapshot string) {
	verify.HostCheckLedgerWrite(b.s.Getenv("HOME"), b.Root, verify.CheckLedgerRecord{
		Name:        r.Name,
		Command:     r.Command,
		Tree:        r.Tree,
		Environment: r.Environment,
		Key:         r.Key,
		Output:      r.Output,
		Snapshot:    snapshot,
	})
}

// ownIntentPaths are the paths Kogen itself put in the checkout for this Build: its Intent's
// folder and the acceptance files the Intent lists.
func (b *Attempt) ownIntentPaths() []string {
	paths := []string{".kogen/intents/" + b.Slug}
	if b.intent != nil {
		paths = append(paths, b.intent.Acceptance...)
	}
	return paths
}

// readsOwnIntent is whether a check may read the Build's own Intent or acceptance files: it is
// the acceptance command, or its text names Kogen's folder, the steps folder or an acceptance
// file. Any other configured check (a compiler, a formatter, a unit test run) is project code
// that has no reason to open them.
func (b *Attempt) readsOwnIntent(c project.Check) bool {
	if strings.Contains(c.Run, ".kogen") {
		return true
	}
	if a := b.Config.Acceptance; a != nil && ((a.Run != "" && c.Run == a.Run) || (a.StepsDir != "" && strings.Contains(c.Run, a.StepsDir))) {
		return true
	}
	return b.intent != nil && slices.ContainsFunc(b.intent.Acceptance, func(p string) bool { return strings.Contains(c.Run, p) })
}

// hostBaseFinder looks up the host record of a baseline check on the Build's start tree without
// the Build's own Intent and acceptance files, which every Build adds to the tree its baseline
// runs on and which differ from Build to Build. The previous Build verified and landed exactly
// that tree. The Verification key hashes the tree too, so its snapshot is made once, for the tree
// without those files, when a record on that tree exists. A check that may read them
// (readsOwnIntent) finds nothing.
func (b *Attempt) hostBaseFinder(tree string, snapshot func(string) verify.ReuseSnapshot) func(c project.Check, environment string) (checkResult, bool) {
	none := func(project.Check, string) (checkResult, bool) { return checkResult{}, false }
	if b.s.Getenv("KOGEN_BASELINE_REUSE") == "off" {
		return none
	}
	base, err := snapshotTree(b.checkRepo(), b.Start, append(slices.Clone(b.Excluded), b.ownIntentPaths()...))
	if err != nil || base == "" || base == tree {
		return none
	}
	var key func(string) string
	return func(c project.Check, environment string) (checkResult, bool) {
		if b.readsOwnIntent(c) {
			return checkResult{}, false
		}
		// The probes of a snapshot are made only for a tree some Build has a record on.
		path := b.hostLedgerPath(checkKey(c.Name, c.Run, base, environment))
		if _, err := os.Stat(path); path == "" || err != nil {
			return checkResult{}, false
		}
		if key == nil {
			key = snapshot(base).Key
		}
		return b.hostLedgerFind(c, base, environment, key(c.Run))
	}
}
