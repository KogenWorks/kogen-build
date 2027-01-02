package build

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
)

// retirementSentences recognizes only standalone affirmative authoring sentences, not code.
func retirementSentences(text string) (map[string]bool, map[string]bool, map[string]map[string]bool) {
	owners, files := map[string]bool{}, map[string]bool{}
	scenarios := map[string]map[string]bool{}
	owner := regexp.MustCompile(`^This change retires Intent ([a-z0-9][a-z0-9-]*)\.$`)
	acceptance := regexp.MustCompile(`^This change retires the acceptance scenarios of Intent ([a-z0-9][a-z0-9-]*)\.$`)
	file := regexp.MustCompile(`^This change retires ([a-zA-Z0-9_.-]+(?:/[a-zA-Z0-9_.-]+)+)\.$`)
	scenario := regexp.MustCompile(`^This change retires scenario (.+) of Intent ([a-z0-9][a-z0-9-]*)\.$`)
	for _, line := range proseLines(text) {
		if strings.Contains(line, "`") {
			continue
		}
		if m := owner.FindStringSubmatch(line); m != nil {
			owners[m[1]] = true
		} else if m := acceptance.FindStringSubmatch(line); m != nil {
			files[".kogen/intents/"+m[1]+"/acceptance.feature"] = true
		} else if m := file.FindStringSubmatch(line); m != nil && path.Clean(m[1]) == m[1] {
			files[m[1]] = true
		} else if m := scenario.FindStringSubmatch(line); m != nil {
			if scenarios[m[2]] == nil {
				scenarios[m[2]] = map[string]bool{}
			}
			scenarios[m[2]][m[1]] = true
		}
	}
	return owners, files, scenarios
}

func proseLines(text string) []string {
	var lines []string
	fence := byte(0)
	fenceLen := 0
	inComment := false
	for _, line := range strings.Split(text, "\n") {
		if inComment {
			if strings.Contains(line, "-->") {
				inComment = false
			}
			continue
		}
		if strings.Contains(line, "<!--") {
			if !strings.Contains(line, "-->") {
				inComment = true
			}
			continue
		}
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		if indent <= 3 && len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			n := 0
			for n < len(trimmed) && trimmed[n] == trimmed[0] {
				n++
			}
			if n >= 3 {
				if fence == 0 {
					fence, fenceLen = trimmed[0], n
				} else if trimmed[0] == fence && n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
					fence = 0
				}
				continue
			}
		}
		if fence != 0 || indent >= 4 || strings.HasPrefix(line, "\t") {
			continue
		}
		lines = append(lines, strings.TrimSpace(line))
	}
	return lines
}

const retireAllIntentFoldersSentence = "This change retires all earlier Intent folders."

func retiresAllIntentFolders(text string) bool {
	return slices.Contains(proseLines(text), retireAllIntentFoldersSentence)
}

func inIntentFolder(p string) bool {
	rest, ok := strings.CutPrefix(p, ".kogen/intents/")
	return ok && strings.Contains(rest, "/")
}

// intentSlugs are the slugs of the Intent folders among paths, longest first: the longest
// matching owner wins for legacy names where slugs overlap.
func intentSlugs(paths []string) []string {
	var slugs []string
	for _, p := range paths {
		if rest, ok := strings.CutPrefix(p, ".kogen/intents/"); ok {
			if slug, _, ok := strings.Cut(rest, "/"); ok && !slices.Contains(slugs, slug) {
				slugs = append(slugs, slug)
			}
		}
	}
	slices.SortStableFunc(slugs, func(a, c string) int { return len(c) - len(a) })
	return slugs
}

// historicalOwner is the Intent other than own that owns path p, "" when none does.
func historicalOwner(slugs []string, own, p string) string {
	if rest, ok := strings.CutPrefix(p, ".kogen/intents/"); ok {
		slug, _, _ := strings.Cut(rest, "/")
		if slug != own {
			return slug
		}
		return ""
	}
	rest, ok := strings.CutPrefix(p, "features/steps/")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	for _, slug := range slugs {
		if strings.HasPrefix(name, slug+"__") || strings.HasPrefix(name, strings.ReplaceAll(slug, "-", "_")+"_") {
			if slug == own {
				return ""
			}
			return slug
		}
	}
	return ""
}

func (b *Attempt) historicalTracked() (map[string]bool, []string, error) {
	listing, err := b.repo.OK("ls-tree", "-r", "--name-only", "-z", b.Start, "--", ".kogen/intents", "features/steps")
	if err != nil {
		return nil, nil, err
	}
	parts := strings.Split(listing, "\x00")
	tracked := map[string]bool{}
	for _, p := range parts {
		if p != "" {
			tracked[p] = true
		}
	}
	slugs, err := b.earlierIntentSlugs()
	return tracked, slugs, err
}

func (b *Attempt) earlierIntentSlugs() ([]string, error) {
	everCommitted, err := b.repo.OK("log", "--format=", "--name-only", "--no-renames", "-z", b.Start, "--", ".kogen/intents")
	if err != nil {
		return nil, err
	}
	return intentSlugs(strings.Split(everCommitted, "\x00")), nil
}

func isHistoricalPrefix(rel string) bool {
	return strings.HasPrefix(rel, ".kogen/intents/") || strings.HasPrefix(rel, "features/steps/")
}

func resolveExistingPath(p string) (string, error) {
	var tail []string
	cur := p
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func resolveWriteCandidates(root, raw string) []string {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return nil
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			raw = home + raw[1:]
		}
	}
	cleanRoot := filepath.Clean(root)
	joined := raw
	if !filepath.IsAbs(joined) {
		joined = filepath.Join(cleanRoot, joined)
	}
	abs := filepath.Clean(joined)
	var out []string
	add := func(base, cand string) {
		rel, err := filepath.Rel(base, cand)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			slash := filepath.ToSlash(rel)
			if !slices.Contains(out, slash) {
				out = append(out, slash)
			}
		}
	}
	add(cleanRoot, abs)
	if resolvedRoot, err := filepath.EvalSymlinks(cleanRoot); err == nil {
		if resolvedAbs, err := resolveExistingPath(joined); err == nil {
			add(resolvedRoot, resolvedAbs)
		}
	}
	return out
}

func historyEditLine(p string) string {
	return "This change edits protected file " + p + ": <reason>."
}

func (b *Attempt) refuseHistoricalWrite(call tools.Call) (string, error) {
	raw, ok := call.Args()["path"].(string)
	if !ok || raw == "" {
		return "", nil
	}
	candidates := resolveWriteCandidates(b.Root, raw)
	check := false
	for _, rel := range candidates {
		if isHistoricalPrefix(rel) {
			check = true
			break
		}
	}
	if !check {
		return "", nil
	}
	tracked, slugs, err := b.historicalTracked()
	if err != nil {
		return "", err
	}
	for _, rel := range candidates {
		owner := historicalOwner(slugs, b.Slug, rel)
		if owner == "" || !tracked[rel] || b.allowsEdit(rel) {
			continue
		}
		return "refused: " + rel + " belongs to earlier Intent " + owner + " and cannot be edited; to permit this edit, put this line on its own in the next request: " + historyEditLine(rel) + " To permit deletion, name the material for retirement in the request and carry it into the approved Intent", nil
	}
	return "", nil
}

// historicalChanges compares the start and candidate trees, returning refused changes and actual retired deletions.
func (b *Attempt) historicalChanges(tree string) ([]string, []string, map[string]string, error) {
	changed, err := b.repo.Changed(b.Start, tree)
	if err != nil || len(changed) == 0 {
		return nil, nil, nil, err
	}
	tracked, slugs, err := b.historicalTracked()
	if err != nil {
		return nil, nil, nil, err
	}
	candidate, err := b.repo.OK("ls-tree", "-r", "--name-only", "-z", tree, "--", ".kogen/intents", "features/steps")
	if err != nil {
		return nil, nil, nil, err
	}
	present := map[string]bool{}
	for _, p := range strings.Split(candidate, "\x00") {
		present[p] = true
	}
	owners, files, scenarios := retirementSentences(b.IntentText)
	if err := b.retiredScenarioFiles(tracked, scenarios, files); err != nil {
		return nil, nil, nil, err
	}
	allFolders := retiresAllIntentFolders(b.IntentText)
	var refused, retired []string
	identities := map[string]string{}
	for _, p := range changed {
		owner := historicalOwner(slugs, b.Slug, p)
		if owner == "" || !tracked[p] {
			continue
		}
		identities[p] = owner
		if !present[p] && (owners[owner] || files[p] || allFolders && inIntentFolder(p)) {
			retired = append(retired, p)
		} else if !present[p] || !b.allowsEdit(p) {
			refused = append(refused, p)
		}
	}
	return refused, retired, identities, nil
}

// historyBlob is the regular-file entry tree holds at p: nil when the path is absent,
// a directory, a symbolic link or any other non-regular entry.
func historyBlob(repo *git.Repo, tree, p string) (*rawSide, error) {
	out, err := repo.OK("ls-tree", "-z", tree, "--", ":(literal)"+p)
	if err != nil {
		return nil, err
	}
	meta, _, ok := strings.Cut(out, "\t")
	if !ok {
		return nil, nil
	}
	f := strings.Split(meta, " ")
	if len(f) != 3 || f[1] != "blob" || (f[0] != "100644" && f[0] != "100755") {
		return nil, nil
	}
	data, err := repo.OK("cat-file", "blob", f[2])
	if err != nil {
		return nil, err
	}
	return &rawSide{f[0], []byte(data)}, nil
}

func (b *Attempt) historyIntact(tree string) error {
	paths, _, owners, err := b.historicalChanges(tree)
	if err != nil {
		return err
	}
	if len(paths) > 0 {
		var slugs []string
		editLines := make([]string, 0, len(paths))
		for _, p := range paths {
			if !slices.Contains(slugs, owners[p]) {
				slugs = append(slugs, owners[p])
			}
			editLines = append(editLines, historyEditLine(p))
		}
		return sys.Fail("candidate", "history_changed", "the Build changed approved historical files: "+strings.Join(paths, ", ")+"; owners: "+strings.Join(slugs, ", ")+"; nothing was committed; discard the edits. To permit the edit, put each line on its own in the next request:\n"+strings.Join(editLines, "\n")+"\nTo permit deletion, name the material for retirement in the request and carry it into the approved Intent", 1)
	}
	return nil
}

// retiredScenarioFiles reads the start-tree feature files in one Git batch. A named
// scenario authorizes a file only when every scenario in that file is named.
func (b *Attempt) retiredScenarioFiles(tracked map[string]bool, scenarios map[string]map[string]bool, files map[string]bool) error {
	var paths []string
	for p := range tracked {
		if !strings.HasPrefix(p, ".kogen/intents/") || !strings.HasSuffix(p, ".feature") {
			continue
		}
		rest := strings.TrimPrefix(p, ".kogen/intents/")
		owner, _, ok := strings.Cut(rest, "/")
		if ok && len(scenarios[owner]) > 0 {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	slices.Sort(paths)
	var input strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&input, "%s:%s\n", b.Start, p)
	}
	cmd := exec.Command("git", "-C", b.Root, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(input.String())
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	r := bufio.NewReader(strings.NewReader(string(out)))
	for _, p := range paths {
		header, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		var hash, kind string
		var size int
		if _, err := fmt.Sscanf(header, "%s %s %d", &hash, &kind, &size); err != nil {
			return err
		}
		if kind != "blob" || size < 0 {
			return fmt.Errorf("invalid Git blob for %s", p)
		}
		data := make([]byte, size+1)
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		owner, _, _ := strings.Cut(strings.TrimPrefix(p, ".kogen/intents/"), "/")
		count := 0
		all := true
		doc := ""
		for _, line := range strings.Split(string(data[:size]), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, `"""`) || strings.HasPrefix(line, "```") {
				marker := line[:3]
				if doc == "" {
					doc = marker
				} else if doc == marker {
					doc = ""
				}
				continue
			}
			if doc != "" {
				continue
			}
			if strings.HasPrefix(line, "# language:") && strings.TrimSpace(strings.TrimPrefix(line, "# language:")) != "en" {
				all = false
			}
			title, ok := strings.CutPrefix(line, "Scenario:")
			if !ok {
				title, ok = strings.CutPrefix(line, "Example:")
			}
			if !ok {
				title, ok = strings.CutPrefix(line, "Scenario Outline:")
			}
			if !ok {
				title, ok = strings.CutPrefix(line, "Scenario Template:")
			}
			if ok {
				count++
				if !scenarios[owner][strings.TrimSpace(title)] {
					all = false
				}
			}
		}
		if count > 0 && all {
			files[p] = true
		}
	}
	return nil
}
