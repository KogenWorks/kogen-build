package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

// The baseline reuse shadow supplies optional baseline reuse evidence. It looks for
// an earlier green result of the same check (same command, start tree and check environment, by
// Verification's reuse key) exists. It logs one reuse_shadow event per evaluated check and collects receipts of the executed ones.
// A failure of the shadow is logged once as reuse_shadow_unavailable.

const (
	reuseReceiptFile  = "kogen-reuse-shadow"
	reuseReceiptBound = 2000
	reuseSourceBase   = "baseline"
	reuseSourcePass   = "pass"
)

// newReuseSnapshot is the Verification snapshot of a tree; tests count its calls through it.
var newReuseSnapshot = verify.NewReuseSnapshot

// reuseReceipt is one line of the receipt file: a check's run under its reuse key.
type reuseReceipt struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Status int    `json:"status"`
	WallMS int64  `json:"wall_ms"`
	Source string `json:"source"`
	Log    string `json:"log"`

	LandedKey string `json:"landed_key,omitempty"`
}

// reuseShadowState is what the shadow keeps for one run log: whether it already reported itself
// unavailable (at most once per run log), and how far the pass events of the run log are read.
type reuseShadowState struct {
	mu          sync.Mutex
	unavailable bool
	offset      int64
	pending     map[string]string // check name -> reuse_sha256 of its command event, until its result
}

var reuseShadowStates sync.Map // *Run -> *reuseShadowState

// reuseShadowState is the state of the Build's run log, nil without a run log.
func (b *Attempt) reuseShadowState() *reuseShadowState {
	if b.Run == nil || b.Run.LogPath == "" {
		return nil
	}
	st, _ := reuseShadowStates.LoadOrStore(b.Run, &reuseShadowState{pending: map[string]string{}})
	return st.(*reuseShadowState)
}

// reuseShadowUnavailable records that the shadow cannot work, once per run log.
func (b *Attempt) reuseShadowUnavailable(reason string) {
	st := b.reuseShadowState()
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.unavailable {
		return
	}
	st.unavailable = true
	if strings.TrimSpace(reason) == "" {
		reason = "unknown failure"
	}
	b.Run.Event(map[string]any{"event": "reuse_shadow_unavailable", "reason": reason})
}

// reuseShadowOff reports whether the shadow cannot work in this run log: it then does nothing.
func (b *Attempt) reuseShadowOff() bool {
	st := b.reuseShadowState()
	if st == nil {
		return true
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.unavailable
}

// reuseReceiptPath is the receipt file, directly under the repository's git common directory.
func reuseReceiptPath(root string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--git-common-dir")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git common directory: %w", err)
	}
	common := strings.TrimSpace(string(out))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return "", fmt.Errorf("git common directory: %w", err)
	}
	return filepath.Join(common, reuseReceiptFile), nil
}

// readReuseReceipts reads the receipt file; a missing file holds no receipt, an unreadable or
// corrupt one is an error.
func readReuseReceipts(path string) ([]reuseReceipt, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("receipt file: %w", err)
	}
	var out []reuseReceipt
	lines := bytes.Split(raw, []byte("\n"))
	for n, line := range lines {
		if n == len(lines)-1 && len(line) == 0 {
			continue
		}
		var fields struct {
			Key       *string `json:"key"`
			Name      *string `json:"name"`
			Status    *int    `json:"status"`
			WallMS    *int64  `json:"wall_ms"`
			Source    *string `json:"source"`
			Log       *string `json:"log"`
			LandedKey string  `json:"landed_key"`
		}
		if err := json.Unmarshal(line, &fields); err != nil || fields.Key == nil || fields.Name == nil || fields.Status == nil || fields.WallMS == nil || fields.Source == nil || fields.Log == nil || *fields.Key == "" || *fields.Name == "" || *fields.Source == "" || *fields.Log == "" {
			return nil, fmt.Errorf("receipt file %s is corrupt at line %d", path, n+1)
		}
		out = append(out, reuseReceipt{Key: *fields.Key, Name: *fields.Name, Status: *fields.Status, WallMS: *fields.WallMS, Source: *fields.Source, Log: *fields.Log, LandedKey: fields.LandedKey})
	}
	return out, nil
}

func reuseReceiptLines(receipts []reuseReceipt) ([]byte, error) {
	var lines []byte
	for _, r := range receipts {
		line, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		lines = append(lines, append(line, '\n')...)
	}
	return lines, nil
}

func replaceReuseReceiptFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".reuse-shadow-")
	if err != nil {
		return fmt.Errorf("receipt file: %w", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("receipt file: %w", err)
	}
	return nil
}

// appendReuseReceipts appends receipts to the file and keeps its newest reuseReceiptBound lines.
func appendReuseReceipts(path string, receipts ...reuseReceipt) error {
	add, err := reuseReceiptLines(receipts)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("receipt file: %w", err)
	}
	if bytes.Count(old, []byte("\n"))+len(receipts) <= reuseReceiptBound {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return fmt.Errorf("receipt file: %w", err)
		}
		_, err = f.Write(add)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("receipt file: %w", err)
		}
		return nil
	}
	all := bytes.Split(bytes.TrimSuffix(append(old, add...), []byte("\n")), []byte("\n"))
	all = all[len(all)-reuseReceiptBound:]
	return replaceReuseReceiptFile(path, append(bytes.Join(all, []byte("\n")), '\n'))
}

// baselineShadow is the shadow of one baseline: the receipt file as the baseline began, and the
// Verification snapshots of the baseline's trees, each made lazily and once: the whole start
// tree, and the start tree without the Build's own Intent paths for a check that cannot read them.
type baselineShadow struct {
	b        *Attempt
	path     string
	receipts []reuseReceipt
	whole    string // the start tree
	without  string // the start tree without the own Intent paths; empty when it is the same tree or unknown
	snaps    map[string]verify.ReuseSnapshot
}

// snapshot is the Verification snapshot of tree, made on first use.
func (sh *baselineShadow) snapshot(tree string) verify.ReuseSnapshot {
	if s, ok := sh.snaps[tree]; ok {
		return s
	}
	s := newReuseSnapshot(sh.b.s, sh.b.deps.Tools, tree, sh.b.Root)
	sh.snaps[tree] = s
	sh.b.cacheHostKey(tree, s.Key)
	return s
}

// wholeKey is the reuse key of a command on the whole start tree (the host ledger's key).
func (sh *baselineShadow) wholeKey(command string) string {
	return sh.snapshot(sh.whole).Key(command)
}

// keyFor is the reuse key of a check: on the start tree without the own Intent paths when the
// check cannot read them, else on the whole start tree.
func (sh *baselineShadow) keyFor(c project.Check) string {
	if sh.without != "" && !sh.b.readsOwnIntent(c) {
		return sh.snapshot(sh.without).Key(c.Run)
	}
	return sh.wholeKey(c.Run)
}

// shadowProbe is the question asked of the shadow before a check runs.
type shadowProbe struct {
	key    string
	hit    *reuseReceipt
	landed bool
}

// reuseShadowBegin starts the shadow of a baseline: it reads the receipt file and finds the
// start tree without the own Intent paths; snapshots are made lazily. tree is the start tree when the caller knows
// it. Nil when the shadow is unavailable; the other methods then do nothing.
func (b *Attempt) reuseShadowBegin(tree string) *baselineShadow {
	if b.reuseShadowOff() {
		return nil
	}
	path, err := reuseReceiptPath(b.Root)
	if err != nil {
		b.reuseShadowUnavailable(err.Error())
		return nil
	}
	receipts, err := readReuseReceipts(path)
	if err != nil {
		b.reuseShadowUnavailable(err.Error())
		return nil
	}
	if tree == "" {
		if tree, err = snapshotTree(b.checkRepo(), b.Start, b.Excluded); err != nil {
			b.reuseShadowUnavailable("start tree: " + err.Error())
			return nil
		}
	}
	sh := &baselineShadow{b: b, path: path, receipts: receipts, whole: tree, snaps: map[string]verify.ReuseSnapshot{}}
	if without, err := snapshotTree(b.checkRepo(), b.Start, append(slices.Clone(b.Excluded), b.ownIntentPaths()...)); err == nil && without != tree {
		sh.without = without
	}
	return sh
}

// probe is the reuse key of a check and the newest green receipt under it, if any.
func (sh *baselineShadow) probe(c project.Check) shadowProbe {
	if sh == nil {
		return shadowProbe{}
	}
	p := shadowProbe{key: sh.keyFor(c)}
	find := func(matches func(reuseReceipt) bool) *reuseReceipt {
		for i := len(sh.receipts) - 1; i >= 0; i-- {
			if r := sh.receipts[i]; matches(r) && r.Status == 0 {
				return &sh.receipts[i]
			}
		}
		return nil
	}
	keyed := func(key string) func(reuseReceipt) bool {
		return func(r reuseReceipt) bool { return r.Key == key }
	}
	p.hit = find(keyed(p.key))
	if p.hit == nil && sh.without != "" && !sh.b.readsOwnIntent(c) {
		if whole := sh.wholeKey(c.Run); whole != p.key {
			if hit := find(keyed(whole)); hit != nil {
				p.key, p.hit = whole, hit
			}
		}
	}
	if p.hit == nil && !sh.b.readsOwnIntent(c) {
		p.hit = find(func(r reuseReceipt) bool { return r.LandedKey == p.key })
		p.landed = p.hit != nil
	}
	return p
}

func (sh *baselineShadow) observeReused(p shadowProbe, name, receipt string) {
	if sh == nil || sh.b.reuseShadowOff() {
		return
	}
	sh.log(name, p.key, true, receipt, 0, 0, true)
}

func (sh *baselineShadow) log(name, key string, wouldReuse bool, receipt string, status int, wallMS int64, agrees bool) {
	sh.b.Run.Event(map[string]any{"event": "reuse_shadow", "name": name, "reuse_sha256": key, "would_reuse": wouldReuse,
		"receipt": receipt, "actual_status": status, "actual_wall_ms": wallMS, "agrees": agrees})
}

// observe logs the reuse_shadow event of a check that ran and keeps its receipt.
func (sh *baselineShadow) observe(p shadowProbe, name string, status int, wallMS int64) {
	if sh == nil || p.key == "" || sh.b.reuseShadowOff() {
		return
	}
	b := sh.b
	wouldReuse, receipt := p.hit != nil, ""
	if p.hit != nil {
		receipt = p.hit.Log
	}
	agrees := !wouldReuse || status == 0
	sh.log(name, p.key, wouldReuse, receipt, status, wallMS, agrees)
	if !agrees {
		b.s.Progress(fmt.Sprintf("kogen: reuse shadow: check %s would have been reused from %s, but it exited %d", name, receipt, status))
	}
	r := reuseReceipt{Key: p.key, Name: name, Status: status, WallMS: wallMS, Source: reuseSourceBase, Log: b.Run.LogPath}
	if err := appendReuseReceipts(sh.path, r); err != nil {
		b.reuseShadowUnavailable(err.Error())
		return
	}
	sh.receipts = append(sh.receipts, r)
}

// passReceipts reads the run log from where it was last read and returns a receipt for every
// configured check that ran in a whole-Intent verification pass since, with the reuse_sha256
// Verification put on that check's command event. A check the pass did not run (the ledger
// answered it) has no command event and no receipt; the baseline's commands carry no key.
func (b *Attempt) passReceipts(st *reuseShadowState) []reuseReceipt {
	checks := map[string]bool{}
	for _, c := range b.Config.Checks {
		checks[c.Name] = true
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	f, err := os.Open(b.Run.LogPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := f.Seek(st.offset, io.SeekStart); err != nil {
		return nil
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	end := bytes.LastIndexByte(raw, '\n')
	if end < 0 {
		return nil
	}
	raw = raw[:end+1]
	var receipts []reuseReceipt
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var e struct {
			Event        string  `json:"event"`
			Name         string  `json:"name"`
			ReuseSHA256  string  `json:"reuse_sha256"`
			BeforeChange bool    `json:"before_change"`
			Status       int     `json:"status"`
			WallMS       float64 `json:"wall_ms"`
		}
		if len(line) == 0 || json.Unmarshal(line, &e) != nil || !checks[e.Name] {
			continue
		}
		switch e.Event {
		case "command":
			if e.ReuseSHA256 != "" && !e.BeforeChange {
				st.pending[e.Name] = e.ReuseSHA256
			}
		case "command_result":
			if key, ok := st.pending[e.Name]; ok {
				delete(st.pending, e.Name)
				receipts = append(receipts, reuseReceipt{Key: key, Name: e.Name, Status: e.Status, WallMS: int64(e.WallMS), Source: reuseSourcePass, Log: b.Run.LogPath})
			}
		}
	}
	st.offset += int64(len(raw))
	return receipts
}

// recordPassReceipts appends the receipts of the whole-Intent verification passes that ran
// since it last looked, so that the next Build starting on the landed tree finds them.
func (b *Attempt) recordPassReceipts() {
	st := b.reuseShadowState()
	if st == nil || len(b.Config.Checks) == 0 || b.reuseShadowOff() {
		return
	}
	receipts := b.passReceipts(st)
	if len(receipts) == 0 {
		return
	}
	path, err := reuseReceiptPath(b.Root)
	if err == nil {
		err = appendReuseReceipts(path, receipts...)
	}
	if err != nil {
		b.reuseShadowUnavailable(err.Error())
	}
}

func (b *Attempt) recordLandedKeys(tree string, results []verify.CommandResult) {
	b.recordPassReceipts()
	if b.reuseShadowOff() {
		return
	}
	path, err := reuseReceiptPath(b.Root)
	if err != nil {
		b.reuseShadowUnavailable(err.Error())
		return
	}
	receipts, err := readReuseReceipts(path)
	if err != nil {
		b.reuseShadowUnavailable(err.Error())
		return
	}
	key := b.hostKeyer(tree)
	changed := false
	for _, c := range b.Config.Checks {
		passed := slices.ContainsFunc(results, func(r verify.CommandResult) bool {
			return r.Name == c.Name && r.Command == c.Run && r.Status == 0
		})
		if !passed || b.readsOwnIntent(c) || key(c.Run) == "" {
			continue
		}
		for i, r := range slices.Backward(receipts) {
			if r.Name == c.Name && r.Status == 0 && r.Source == reuseSourcePass && r.Log == b.Run.LogPath {
				receipts[i].LandedKey = key(c.Run)
				changed = true
				break
			}
		}
	}
	if !changed {
		return
	}
	data, err := reuseReceiptLines(receipts)
	if err == nil {
		err = replaceReuseReceiptFile(path, data)
	}
	if err != nil {
		b.reuseShadowUnavailable(err.Error())
	}
}
