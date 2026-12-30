package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	slowdownMinMS      int64 = 3000
	slowdownPercentNum int64 = 10
	slowdownPercentDen int64 = 100

	timingPassed   = "passed"
	timingAllowed  = "allowed"
	timingRepaired = "repaired"
	timingStopped  = "stopped"
)

var slowdownAllowancePattern = regexp.MustCompile(`^May add ([0-9]+) seconds to check (\S+)\.$`)

type checkTime struct {
	Base     string `json:"base,omitempty"`
	WallMS   int64  `json:"wall_ms"`
	Measured bool   `json:"measured"`
}

type CheckTiming struct {
	Name            string  `json:"name"`
	Status          string  `json:"status"`
	BaseMS          int64   `json:"base_ms"`
	CandidateMS     int64   `json:"candidate_ms"`
	BaseRunsMS      []int64 `json:"base_runs_ms,omitempty"`
	CandidateRunsMS []int64 `json:"candidate_runs_ms,omitempty"`
	AllowedSeconds  int     `json:"allowed_seconds,omitempty"`
	Load            string  `json:"load,omitempty"`
	Measured        bool    `json:"measured"`
}

type alternatingResult struct {
	baseRuns []int64
	candRuns []int64
	failed   *verify.CommandResult
}

type timingLogger struct {
	next     verify.Logger
	mu       sync.Mutex
	measured map[string]int64
}

func (l *timingLogger) Log(event map[string]any) {
	if l.next != nil {
		l.next.Log(event)
	}
	if event["event"] != "command_result" {
		return
	}
	name, _ := event["name"].(string)
	if name == "" || !statusZero(event["status"]) {
		return
	}
	wall, ok := eventWallMS(event["wall_ms"])
	if !ok {
		return
	}
	l.mu.Lock()
	if l.measured == nil {
		l.measured = map[string]int64{}
	}
	l.measured[name] = wall
	l.mu.Unlock()
}

func (l *timingLogger) times() map[string]int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.measured) == 0 {
		return nil
	}
	out := make(map[string]int64, len(l.measured))
	for k, v := range l.measured {
		out[k] = v
	}
	return out
}

func statusZero(v any) bool {
	switch n := v.(type) {
	case int:
		return n == 0
	case int64:
		return n == 0
	case float64:
		return n == 0
	case json.Number:
		i, err := n.Int64()
		return err == nil && i == 0
	default:
		return false
	}
}

func eventWallMS(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		if n < 0 {
			return 0, false
		}
		return int64(n), true
	case int64:
		if n < 0 {
			return 0, false
		}
		return n, true
	case float64:
		if n < 0 {
			return 0, false
		}
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil || i < 0 {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func (b *Attempt) mergePassTimes(times map[string]int64) {
	if len(times) == 0 {
		return
	}
	if b.lastPassTimes == nil {
		b.lastPassTimes = make(map[string]int64, len(times))
	}
	for k, v := range times {
		b.lastPassTimes[k] = v
	}
}

func (b *Attempt) renamePassTimes(checks []project.Check) {
	if len(b.lastPassTimes) == 0 {
		return
	}
	renamed := make(map[string]int64, len(b.lastPassTimes))
	for k, v := range b.lastPassTimes {
		if n, ok := strings.CutPrefix(k, "stage-removal-"); ok {
			if i, err := strconv.Atoi(n); err == nil && i >= 1 && i <= len(checks) {
				renamed[checks[i-1].Name] = v
				continue
			}
		}
		renamed[k] = v
	}
	b.lastPassTimes = renamed
}

func (b *Attempt) recordBaselineTime(name string, wallMS int64) {
	if b.CheckBaselineTimes == nil {
		b.CheckBaselineTimes = map[string]checkTime{}
	}
	b.CheckBaselineTimes[name] = checkTime{Base: b.Start, WallMS: wallMS, Measured: true}
}

func (b *Attempt) baselineMeasuredTime(name string) (int64, bool) {
	if b.CheckBaselineTimes == nil {
		return 0, false
	}
	t, ok := b.CheckBaselineTimes[name]
	if !ok || !t.Measured || t.Base != b.Start {
		return 0, false
	}
	return t.WallMS, true
}

func slowdownAllowances(intentText string, checks []project.Check) map[string]int {
	declared := make(map[string]bool, len(checks))
	for _, c := range checks {
		declared[c.Name] = true
	}
	out := map[string]int{}
	for _, line := range strings.Split(intentText, "\n") {
		m := slowdownAllowancePattern.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 3 {
			continue
		}
		name := m[2]
		if !declared[name] {
			continue
		}
		if _, exists := out[name]; exists {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 0 {
			continue
		}
		out[name] = n
	}
	return out
}

func isClearlySlowerMS(baseMS, candMS int64, allowSeconds int) bool {
	diff := candMS - baseMS
	if allowSeconds > 0 {
		diff -= int64(allowSeconds) * 1000
	}
	return diff > slowdownMinMS && diff*slowdownPercentDen > baseMS*slowdownPercentNum
}

func loadAverage() string {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return "unavailable"
	}
	fields := strings.Fields(string(raw))
	if len(fields) >= 3 {
		return strings.Join(fields[:3], " ")
	}
	if len(fields) > 0 {
		return fields[0]
	}
	return "unavailable"
}

func formatMS(ms int64) string {
	return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
}

func formatMSList(runs []int64) string {
	parts := make([]string, len(runs))
	for i, ms := range runs {
		parts[i] = formatMS(ms)
	}
	return strings.Join(parts, ", ")
}

func (b *Attempt) prepareSlowdownBase(ctx context.Context) (dir, tree string, baseSetupFailed bool, err error) {
	dir, err = os.MkdirTemp("", "kogen-slowdown-base-*")
	if err != nil {
		return "", "", false, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()
	archive := filepath.Join(dir, "base.tar")
	if _, err = b.checkRepo().OK("archive", "--format=tar", "--output="+archive, b.Start); err != nil {
		return "", "", false, err
	}
	tree = filepath.Join(dir, "tree")
	if err = os.Mkdir(tree, 0o700); err != nil {
		return "", "", false, err
	}
	if err = extractTar(archive, tree); err != nil {
		return "", "", false, err
	}
	if err = ctx.Err(); err != nil {
		return "", "", false, err
	}
	if len(b.Config.Setup) > 0 {
		ready := &verify.Readiness{Root: b.Root, Repo: b.checkRepo(), Config: b.Config, Tools: b.deps.Tools}
		if serr := ready.Setup(ctx, b.s, tree, false); serr != nil {
			if _, ok := setupFailed(serr); ok {
				return "", "", true, nil
			}
			return "", "", false, serr
		}
		if err = ctx.Err(); err != nil {
			return "", "", false, err
		}
	}
	cleanup = false
	return dir, tree, false, nil
}

func (b *Attempt) runTimedCheck(command, dir string) (sys.Result, int64, error) {
	if b.slowdownRunner != nil {
		return b.slowdownRunner(command, dir)
	}
	started := time.Now()
	res, err := b.runCheckCommand(command, dir)
	wall := time.Since(started).Milliseconds()
	return res, wall, err
}

func (b *Attempt) runAlternatingCheck(ctx context.Context, baseTree string, c project.Check) (alternatingResult, error) {
	var out alternatingResult
	sides := []struct {
		label string
		dir   string
	}{
		{label: "base", dir: baseTree},
		{label: "candidate", dir: b.Root},
		{label: "base", dir: baseTree},
		{label: "candidate", dir: b.Root},
	}
	for _, side := range sides {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		res, wall, err := b.runTimedCheck(c.Run, side.dir)
		if err != nil {
			return out, err
		}
		b.Run.Event(map[string]any{
			"event":   "check_timing_run",
			"name":    c.Name,
			"command": c.Run,
			"side":    side.label,
			"status":  res.Status,
			"wall_ms": wall,
		})
		if res.Status != 0 {
			failed := verify.CommandResult{Name: c.Name, Command: c.Run, Status: res.Status, Output: verify.Cap(res.Output)}
			out.failed = &failed
			return out, nil
		}
		if side.label == "base" {
			out.baseRuns = append(out.baseRuns, wall)
		} else {
			out.candRuns = append(out.candRuns, wall)
		}
	}
	return out, nil
}

func recordTiming(list []CheckTiming, item CheckTiming) []CheckTiming {
	for i := range list {
		if list[i].Name == item.Name {
			list[i] = item
			return list
		}
	}
	return append(list, item)
}

func (b *Attempt) checkSlowdown(ctx context.Context, pass *verify.Pass) (feedback string, stopErr error, failed bool) {
	if b.SetupRepair != "" || b.Config == nil || len(b.Config.Checks) == 0 || pass == nil || !pass.Clean || len(pass.Moved) != 0 || slices.ContainsFunc(pass.Setup, commandFailed) {
		return "", nil, false
	}
	if pass.Tree != "" && b.StartTree != "" && pass.Tree == b.StartTree {
		return "", nil, false
	}
	baselineFailed := map[string]bool{}
	for _, r := range b.baselineFailures() {
		baselineFailed[r.Name] = true
	}
	allowances := slowdownAllowances(b.IntentText, b.Config.Checks)
	var baseDir, baseTree string
	defer func() {
		if baseDir != "" {
			if rerr := os.RemoveAll(baseDir); rerr != nil && stopErr == nil {
				stopErr = rerr
			}
		}
	}()
	var slow []CheckTiming
	for _, c := range b.Config.Checks {
		if isSyntheticCheck(c.Name) || baselineFailed[c.Name] {
			continue
		}
		if _, excused := b.excusedCheck(c.Name, pass.N); excused {
			continue
		}
		pr, ok := passCheck(pass, c.Name)
		if !ok || pr.Status != 0 {
			continue
		}
		baseMS, hasBase := b.baselineMeasuredTime(c.Name)
		candMS, hasCand := b.lastPassTimes[c.Name]
		allow := allowances[c.Name]
		needsCompare := !hasBase || !hasCand || isClearlySlowerMS(baseMS, candMS, 0)
		var entry CheckTiming
		if !needsCompare {
			status := timingPassed
			if slices.Contains(b.SlowdownRepaired, c.Name) {
				status = timingRepaired
			}
			entry = CheckTiming{
				Name:           c.Name,
				Status:         status,
				BaseMS:         baseMS,
				CandidateMS:    candMS,
				AllowedSeconds: allow,
				Measured:       false,
			}
			b.CheckTimings = recordTiming(b.CheckTimings, entry)
			continue
		}
		if baseTree == "" {
			var baseSetupFailed bool
			var perr error
			baseDir, baseTree, baseSetupFailed, perr = b.prepareSlowdownBase(ctx)
			if perr != nil {
				return "", perr, false
			}
			if baseSetupFailed {
				return "", nil, false
			}
		}
		b.s.Progress(fmt.Sprintf("kogen: timing check %s (alternating base and candidate)", c.Name))
		alt, err := b.runAlternatingCheck(ctx, baseTree, c)
		if err != nil {
			return "", err, false
		}
		if alt.failed != nil {
			replaced := false
			for i := range pass.Checks {
				if pass.Checks[i].Name == c.Name {
					pass.Checks[i] = *alt.failed
					replaced = true
					break
				}
			}
			if !replaced {
				pass.Checks = append(pass.Checks, *alt.failed)
			}
			if !slices.Contains(pass.Failing, c.Name) {
				pass.Failing = append(pass.Failing, c.Name)
			}
			pass.Green = false
			b.LastPass = pass
			b.Repairs++
			return b.PassFeedback(*pass, "finish"), nil, true
		}
		baseFast := min(alt.baseRuns[0], alt.baseRuns[1])
		candFast := min(alt.candRuns[0], alt.candRuns[1])
		load := loadAverage()
		rawSlower := isClearlySlowerMS(baseFast, candFast, 0)
		exceedsAllowance := isClearlySlowerMS(baseFast, candFast, allow)
		entry = CheckTiming{
			Name:            c.Name,
			BaseMS:          baseFast,
			CandidateMS:     candFast,
			BaseRunsMS:      alt.baseRuns,
			CandidateRunsMS: alt.candRuns,
			AllowedSeconds:  allow,
			Load:            load,
			Measured:        true,
		}
		switch {
		case exceedsAllowance:
			slow = append(slow, entry)
		case rawSlower && allow > 0:
			entry.Status = timingAllowed
			b.CheckTimings = recordTiming(b.CheckTimings, entry)
		case slices.Contains(b.SlowdownRepaired, c.Name):
			entry.Status = timingRepaired
			b.CheckTimings = recordTiming(b.CheckTimings, entry)
		default:
			entry.Status = timingPassed
			b.CheckTimings = recordTiming(b.CheckTimings, entry)
		}
	}
	if len(slow) == 0 {
		b.SlowdownStopped = false
		return "", nil, false
	}
	if !b.SlowdownRepairUsed {
		b.SlowdownRepairUsed = true
		b.SlowdownStopped = false
		for i := range slow {
			slow[i].Status = timingRepaired
			if !slices.Contains(b.SlowdownRepaired, slow[i].Name) {
				b.SlowdownRepaired = append(b.SlowdownRepaired, slow[i].Name)
			}
			b.CheckTimings = recordTiming(b.CheckTimings, slow[i])
		}
		b.Run.Event(map[string]any{"event": "check_slowdown", "action": "repair", "checks": slow})
		pass.Green = false
		b.LastPass = pass
		if err := b.Track(); err != nil {
			return "", err, false
		}
		return formatSlowdownFeedback(slow), nil, true
	}
	b.SlowdownStopped = true
	for i := range slow {
		slow[i].Status = timingStopped
		b.CheckTimings = recordTiming(b.CheckTimings, slow[i])
	}
	b.Run.Event(map[string]any{"event": "check_slowdown", "action": "stop", "checks": slow})
	pass.Green = false
	b.LastPass = pass
	if err := b.Track(); err != nil {
		return "", err, false
	}
	return "", formatSlowdownStop(slow), false
}

func formatSlowdownFeedback(slow []CheckTiming) string {
	lines := []string{
		"Check slowdown detected (1 of 1 slowdown repair; does not use an ordinary repair round):",
		"",
	}
	for _, s := range slow {
		allowNote := ""
		if s.AllowedSeconds > 0 {
			allowNote = fmt.Sprintf(", plus %ds allowed", s.AllowedSeconds)
		}
		lines = append(lines,
			fmt.Sprintf("- check %s: candidate faster run %s is clearly slower than base faster run %s (more than 10%% and more than 3s longer%s).",
				s.Name, formatMS(s.CandidateMS), formatMS(s.BaseMS), allowNote),
			fmt.Sprintf("  base runs: %s", formatMSList(s.BaseRunsMS)),
			fmt.Sprintf("  candidate runs: %s", formatMSList(s.CandidateRunsMS)),
			fmt.Sprintf("  machine load: %s", s.Load),
		)
	}
	lines = append(lines,
		"",
		"Let new slow tests run beside the others and remove new waiting. Do not remove, skip or weaken a test to get faster.",
	)
	return strings.Join(lines, "\n")
}

func formatSlowdownStop(slow []CheckTiming) *sys.Error {
	names := make([]string, len(slow))
	var lines []string
	for i, s := range slow {
		names[i] = s.Name
		allowNote := ""
		if s.AllowedSeconds > 0 {
			allowNote = fmt.Sprintf(", %ds allowed", s.AllowedSeconds)
		}
		lines = append(lines,
			fmt.Sprintf("check %s: base faster %s (runs: %s), candidate faster %s (runs: %s), load %s%s",
				s.Name, formatMS(s.BaseMS), formatMSList(s.BaseRunsMS),
				formatMS(s.CandidateMS), formatMSList(s.CandidateRunsMS), s.Load, allowNote),
		)
	}
	e := sys.Fail("candidate", "check_slower",
		"check slowdown remains after the slowdown repair ("+strings.Join(names, ", ")+"); nothing was landed", 1)
	e.Lines = lines
	return e
}

func (b *Attempt) timingLines() []string {
	if len(b.CheckTimings) == 0 {
		return nil
	}
	lines := []string{"  check timings:"}
	for _, t := range b.CheckTimings {
		detail := t.Status
		if t.AllowedSeconds > 0 && t.Status == timingAllowed {
			detail = fmt.Sprintf("%s; +%ds allowed", t.Status, t.AllowedSeconds)
		}
		if len(t.BaseRunsMS) > 0 && len(t.CandidateRunsMS) > 0 {
			lines = append(lines, fmt.Sprintf("    %s: %s -> %s (%s; base runs %s; candidate runs %s; load %s)",
				t.Name, formatMS(t.BaseMS), formatMS(t.CandidateMS), detail,
				formatMSList(t.BaseRunsMS), formatMSList(t.CandidateRunsMS), t.Load))
		} else {
			lines = append(lines, fmt.Sprintf("    %s: %s -> %s (%s)",
				t.Name, formatMS(t.BaseMS), formatMS(t.CandidateMS), detail))
		}
	}
	return lines
}
