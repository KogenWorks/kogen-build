package build

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	privateInfoCheck          = "private-information"
	privateInfoClosingMessage = "Remove each reported value from the reported line or rename the reported file. Do not commit private information."
)

const (
	privateKindSecret  = "secret"
	privateKindPath    = "personal path"
	privateKindNetwork = "private network address"
	privateKindWord    = "private word"
)

type privateInfoFinding struct {
	path      string
	where     string
	kind      string
	homeNames []string
}

var (
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`-----BEGIN (?:[A-Z0-9 ]* )?PRIVATE KEY(?: BLOCK)?-----`),
		regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA)[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,})\b`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_\-]{20,}\b`),
		regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
		regexp.MustCompile(`\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b`),
		regexp.MustCompile(`\bsk-(?:proj-|ant-|api03-)?[A-Za-z0-9_\-]{20,}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`),
		regexp.MustCompile(`\bhf_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bnpm_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bpypi-[A-Za-z0-9_\-]{20,}\b`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`),
		regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._\-+/=]{20,}\b`),
	}
	addressPattern     = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.\-]*://[^:/\s@]+:([^/\s]+)@[^\s]`)
	assignmentPattern  = regexp.MustCompile(`(?i)\b(?:password|passwd|secret|api_?key|access_?token|auth_?token|client_?secret)\s*[:=]\s*["']([^"'\s]{6,})["']`)
	syntheticMarkers   = []string{"synthetic", "placeholder", "dummy", "example", "fake", "fixture"}
	placeholderPattern = regexp.MustCompile(`^(?:password|<[A-Za-z][A-Za-z0-9_.\-]*>|\$[A-Za-z_][A-Za-z0-9_]*|\$\{[A-Za-z_][A-Za-z0-9_]*\})$`)
	markerWordPattern  = regexp.MustCompile(`(?i)[_\-]*(?:password|` + strings.Join(syntheticMarkers, "|") + `)[_\-]*`)
	unixHomePattern    = regexp.MustCompile(`(?:/Users|/home)/([A-Za-z_][A-Za-z0-9._-]*)`)
	windowsHomePattern = regexp.MustCompile(`(?i)[A-Za-z]:[/\\]Users[/\\]([A-Za-z_][A-Za-z0-9._-]*)`)
	ipv4Pattern        = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)
	ipv6Pattern        = regexp.MustCompile(`[0-9A-Fa-f:]{2,}`)
	cgnatPrefix        = netip.MustParsePrefix("100.64.0.0/10")
	hunkHeaderPattern  = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)
)

func (b *Attempt) checkAddedPrivateInfo(pass *verify.Pass) error {
	if !pass.Clean || pass.Tree == "" {
		return nil
	}
	findings, err := b.findPrivateInfo(pass.Tree)
	if err != nil || len(findings) == 0 {
		return err
	}
	protected := b.builderProtected()
	if slices.ContainsFunc(findings, func(f privateInfoFinding) bool {
		return f.path == "" || slices.Contains(protected, f.path)
	}) {
		return privateInfoRefusal(findings)
	}
	pass.Checks = append(pass.Checks, verify.CommandResult{
		Name:    privateInfoCheck,
		Command: "build.findPrivateInfo",
		Status:  1,
		Output:  formatPrivateInfo(findings) + "\n" + privateInfoClosingMessage,
	})
	pass.Failing = append(pass.Failing, privateInfoCheck)
	pass.Green = false
	return nil
}

func (b *Attempt) checkPrivateInfo(tree string) error {
	findings, err := b.findPrivateInfo(tree)
	if err != nil || len(findings) == 0 {
		return err
	}
	return privateInfoRefusal(findings)
}

func privateInfoRefusal(findings []privateInfoFinding) error {
	return sys.Fail("candidate", "private_information",
		"refused to commit private information; nothing was committed and edits are left in place:\n"+formatPrivateInfo(findings), 1)
}

func formatPrivateInfo(findings []privateInfoFinding) string {
	var lines []string
	for _, f := range findings {
		lines = append(lines, "  "+f.where+": "+f.kind)
	}
	return strings.Join(lines, "\n")
}

func (b *Attempt) findPrivateInfo(tree string) ([]privateInfoFinding, error) {
	home := b.s.Getenv("HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	words, err := loadPrivateWords(home)
	if err != nil {
		return nil, sys.Fail("candidate", "private_information", "cannot read private words file; nothing was committed", 1)
	}
	var findings []privateInfoFinding
	badNames := map[string]bool{}
	addedNames, err := b.addedOrRenamedPaths(tree)
	if err != nil {
		return nil, err
	}
	for _, p := range addedNames {
		kinds := scanPrivateInfo("", p, words)
		if len(kinds) > 0 {
			badNames[p] = true
			for _, k := range kinds {
				findings = append(findings, privateInfoFinding{path: p, where: "file name", kind: k})
			}
		}
	}
	diff, err := b.repo.OK("diff", "--unified=0", "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", b.Start, tree)
	if err != nil {
		return nil, err
	}
	added, err := b.withoutHeldHomePaths(scanDiffAddedLines(diff, words, badNames))
	if err != nil {
		return nil, err
	}
	findings = append(findings, added...)
	msg := git.CommitMessage(b.intent.Title, b.Slug)
	msgSeen := map[string]bool{}
	for _, line := range strings.Split(msg, "\n") {
		for _, k := range scanPrivateInfo("", line, words) {
			if !msgSeen[k] {
				msgSeen[k] = true
				findings = append(findings, privateInfoFinding{where: "commit message", kind: k})
			}
		}
	}
	b.privateBadNames = badNames
	return findings, nil
}

func (b *Attempt) withoutHeldHomePaths(findings []privateInfoFinding) ([]privateInfoFinding, error) {
	var names []string
	for _, f := range findings {
		names = append(names, f.homeNames...)
	}
	if len(names) == 0 {
		return findings, nil
	}
	slices.Sort(names)
	held, err := b.heldHomeNames(slices.Compact(names))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(findings, func(f privateInfoFinding) bool {
		return f.kind == privateKindPath && !slices.ContainsFunc(f.homeNames, func(name string) bool { return !held[name] })
	}), nil
}

func (b *Attempt) heldHomeNames(names []string) (map[string]bool, error) {
	args := []string{"grep", "-I", "-h", "-i", "-F", "--no-line-number", "--no-column", "--no-color"}
	for _, name := range names {
		args = append(args, "-e", "/"+name, "-e", `\`+name)
	}
	res, err := b.repo.Run(append(args, b.Start, "--")...)
	if err != nil {
		return nil, err
	}
	const noLineMatched = 1
	if res.Status != 0 && res.Status != noLineMatched {
		return nil, sys.Fail("candidate", "private_information", "cannot search the committed files for home folders; nothing was committed", 1)
	}
	held := map[string]bool{}
	for _, line := range strings.Split(res.Stdout, "\n") {
		for _, name := range personalHomeNames(line) {
			held[name] = true
		}
	}
	return held, nil
}

func (b *Attempt) addedOrRenamedPaths(tree string) ([]string, error) {
	out, err := b.repo.OK("diff", "--name-status", "-z", "--diff-filter=ARC", b.Start, tree)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	fields := strings.Split(out, "\x00")
	var paths []string
	for i := 0; i < len(fields); {
		status := fields[i]
		i++
		if status == "" {
			continue
		}
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if i+1 < len(fields) {
				paths = append(paths, fields[i+1])
			}
			i += 2
			continue
		}
		if i < len(fields) {
			paths = append(paths, fields[i])
		}
		i++
	}
	return paths, nil
}

func loadPrivateWords(home string) ([]string, error) {
	if home == "" {
		return nil, nil
	}
	path := filepath.Join(home, ".kogen", "private-words.txt")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var words []string
	for _, raw := range strings.Split(string(data), "\n") {
		w := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(raw, "\r")))
		if w != "" {
			words = append(words, w)
		}
	}
	return words, nil
}

func scanDiffAddedLines(diff string, words []string, badNames map[string]bool) []privateInfoFinding {
	var findings []privateInfoFinding
	var currentPath string
	inHunk := false
	lineNum := 0
	kindsByLine := map[string][]string{}
	for _, raw := range strings.Split(diff, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if strings.HasPrefix(line, "diff --git ") {
			currentPath = ""
			inHunk = false
			lineNum = 0
			continue
		}
		if !inHunk && strings.HasPrefix(line, "+++ ") {
			target := strings.TrimPrefix(line, "+++ ")
			if target == "/dev/null" {
				currentPath = ""
				continue
			}
			if strings.HasPrefix(target, "\"") {
				if unquoted, err := strconv.Unquote(target); err == nil {
					target = unquoted
				}
			}
			currentPath = strings.TrimPrefix(target, "b/")
			clear(kindsByLine)
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			m := hunkHeaderPattern.FindStringSubmatch(line)
			if m != nil {
				n, err := strconv.Atoi(m[1])
				if err == nil {
					lineNum = n
					inHunk = true
				}
			}
			continue
		}
		if !inHunk || currentPath == "" {
			continue
		}
		if strings.HasPrefix(line, "+") {
			kinds, scanned := kindsByLine[line]
			if !scanned {
				kinds = scanPrivateInfo(currentPath, line[1:], words)
				kindsByLine[line] = kinds
			}
			for _, k := range kinds {
				where := fmt.Sprintf("%s:%d", currentPath, lineNum)
				if badNames[currentPath] {
					where = fmt.Sprintf("file name:%d", lineNum)
				}
				finding := privateInfoFinding{path: currentPath, where: where, kind: k}
				if k == privateKindPath {
					finding.homeNames = personalHomeNames(line[1:])
				}
				findings = append(findings, finding)
			}
			lineNum++
		}
	}
	return findings
}

func scanPrivateInfo(filePath, text string, words []string) []string {
	var kinds []string
	if containsSecret(filePath, text) {
		kinds = append(kinds, privateKindSecret)
	}
	if containsPersonalPath(text) {
		kinds = append(kinds, privateKindPath)
	}
	if containsPrivateNetwork(text) {
		kinds = append(kinds, privateKindNetwork)
	}
	if containsPrivateWord(text, words) {
		kinds = append(kinds, privateKindWord)
	}
	return kinds
}

func containsSecret(filePath, text string) bool {
	apartFromMarkerWords := markerWordPattern.ReplaceAllString(text, " ")
	for _, re := range secretPatterns {
		if re.MatchString(text) || re.MatchString(apartFromMarkerWords) {
			return true
		}
	}
	synthetics := allowsSyntheticValues(filePath)
	for _, pattern := range []*regexp.Regexp{addressPattern, assignmentPattern} {
		for _, m := range pattern.FindAllStringSubmatch(text, -1) {
			if !placeholderPattern.MatchString(m[1]) && (!synthetics || !isSyntheticValue(m[1])) {
				return true
			}
		}
	}
	return false
}

func allowsSyntheticValues(filePath string) bool {
	dirs, name := path.Split(filePath)
	dirs = "/" + dirs
	for _, dir := range []string{"/features/steps/", "/spec/steps/", "/spec/features/", "/test/", "/tests/", "/testdata/", "/fixtures/"} {
		if strings.Contains(dirs, dir) {
			return true
		}
	}
	return strings.Contains(name, "_test.") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.")
}

func isSyntheticValue(value string) bool {
	lower := strings.ToLower(value)
	return slices.ContainsFunc(syntheticMarkers, func(marker string) bool { return strings.Contains(lower, marker) })
}

func containsPersonalPath(text string) bool {
	return len(personalHomeNames(text)) > 0
}

func personalHomeNames(text string) []string {
	var names []string
	for _, re := range []*regexp.Regexp{unixHomePattern, windowsHomePattern} {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			if len(m) < 4 {
				continue
			}
			if m[0] > 0 && !isPathLeadBoundary(text[m[0]-1]) {
				continue
			}
			if m[1] < len(text) && !isPathTrailBoundary(text[m[1]]) {
				continue
			}
			name := strings.ToLower(text[m[2]:m[3]])
			if name != "example" && name != "user" {
				names = append(names, name)
			}
		}
	}
	return names
}

func isPathLeadBoundary(c byte) bool {
	switch c {
	case ' ', '\t', '"', '\'', '`', '=', ':', '(', ',', '[', ';', '{', '<', '/':
		return true
	}
	return false
}

func isPathTrailBoundary(c byte) bool {
	switch c {
	case '/', '\\', ' ', '\t', '\r', '\n', '"', '\'', '`', ')', ',', ']', '}', ';', ':', '>', '<':
		return true
	}
	return false
}

func containsPrivateNetwork(text string) bool {
	for _, idx := range ipv4Pattern.FindAllStringIndex(text, -1) {
		if idx[0] > 0 && text[idx[0]-1] == '.' {
			continue
		}
		if idx[1] < len(text) && text[idx[1]] == '.' {
			continue
		}
		addr, err := netip.ParseAddr(text[idx[0]:idx[1]])
		if err == nil && isPrivateIP(addr) {
			return true
		}
	}
	for _, cand := range ipv6Pattern.FindAllString(text, -1) {
		if !strings.Contains(cand, ":") {
			continue
		}
		trimmed := strings.Trim(cand, ":")
		if strings.HasPrefix(cand, "::") {
			trimmed = "::" + strings.TrimLeft(cand, ":")
		}
		if strings.HasSuffix(cand, "::") {
			trimmed = strings.TrimRight(trimmed, ":") + "::"
		}
		addr, err := netip.ParseAddr(trimmed)
		if err != nil {
			addr, err = netip.ParseAddr(cand)
		}
		if err == nil && addr.Is6() && isPrivateIP(addr.Unmap()) {
			return true
		}
	}
	return false
}

func isPrivateIP(addr netip.Addr) bool {
	return addr.IsPrivate() || addr.IsLinkLocalUnicast() || cgnatPrefix.Contains(addr)
}

func containsPrivateWord(text string, words []string) bool {
	if len(words) == 0 || text == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, w := range words {
		if containsWholeWord(lower, w) {
			return true
		}
	}
	return false
}

func containsWholeWord(text, word string) bool {
	offset := 0
	for {
		idx := strings.Index(text[offset:], word)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(word)
		leftOK := true
		if start > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:start])
			leftOK = !isWordRune(r)
		}
		rightOK := true
		if end < len(text) {
			r, _ := utf8.DecodeRuneInString(text[end:])
			rightOK = !isWordRune(r)
		}
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}
