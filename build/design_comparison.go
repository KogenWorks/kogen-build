package build

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// Before Review, an external builder that can open images compares its green candidate with the
// approved pictures of the Intent's kogen-design-reference entries: the green round goes back to
// the same session with each picture and the kept capture of that pass, and the comparison counts
// when one round opened both files of every pair. That proves the files were opened, not how well
// the builder looked; Review compares on its own.

const designReferenceFence = "```kogen-design-reference"

const designComparisonText = "All checks pass. Before Review, compare what you built with the approved picture. For each pair below open both files now, one directly after the other, and compare them part by part within the entry's governs: every element, its place, size, spacing, colour, text weight and icon. Within governs, everything the picture shows is required, and an element the picture does not show is a difference. Sample data (names, counts, dates), the device's own status bar and content that neither picture shows are not differences. Name each difference. Repair every difference that the entry's accepted_differences does not name, all of them in this round. A picture opened in an earlier round does not count. If nothing is left to repair, finish without an edit and list the parts you compared."

// designReference is what Build reads of a kogen-design-reference entry.
type designReference struct {
	File    string `json:"file"`
	Capture string `json:"capture"`
}

// designReferences are the entries of the Intent text's top-level, closed
// kogen-design-reference blocks that hold a JSON array of objects, read as the independent
// review reads them: a block inside another fence declares nothing.
func designReferences(text string) []designReference {
	if review.IsRequestIntent(text) {
		return nil
	}
	var out []designReference
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	fence := "" // the open fence of any other block
	for i := 0; i < len(lines); i++ {
		trim := strings.TrimSpace(lines[i])
		switch {
		case fence != "":
			if strings.HasPrefix(trim, fence) && strings.Trim(trim, fence[:1]) == "" {
				fence = ""
			}
		case lines[i] == designReferenceFence:
			end := i + 1
			for end < len(lines) && lines[end] != "```" {
				end++
			}
			var entries []designReference
			if end < len(lines) && json.Unmarshal([]byte(strings.Join(lines[i+1:end], "\n")), &entries) == nil {
				out = append(out, entries...)
			}
			i = end
		case strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~"):
			fence = trim[:len(trim)-len(strings.TrimLeft(trim, trim[:1]))]
		}
	}
	return out
}

// citedPath is where the checkout holds the approved picture a design reference cites.
func (b *Attempt) citedPath(file string) string {
	return filepath.Join(b.Root, ".kogen/local/knowledge/cited", file)
}

// designPair is an approved picture and the kept capture it is compared with.
type designPair struct {
	Picture string `json:"picture"`
	Capture string `json:"capture"`
}

// designPairs are the pairs to compare for a green pass: one for each entry whose capture the
// pass kept. There are none for the native builder or an executor without images.
func (b *Attempt) designPairs(pass verify.Pass) []designPair {
	if b.ext == nil || pass.Acceptance == nil || pass.Acceptance.Captures == nil {
		return nil
	}
	if caps, _ := b.ext.desc.For(executor.RoleBuild); !caps.Images {
		return nil
	}
	kept := map[string]string{}
	for _, c := range pass.Acceptance.Captures.Kept {
		kept[c.Name] = c.Path
	}
	var pairs []designPair
	for _, r := range designReferences(b.IntentText) {
		if capture, ok := kept[r.Capture]; ok {
			pairs = append(pairs, designPair{Picture: b.citedPath(r.File), Capture: capture})
		}
	}
	return pairs
}

// designComparison is a comparison the builder was asked for.
type designComparison struct {
	pass     verify.Pass // the green pass whose captures are compared
	pairs    []designPair
	opened   map[string]bool // files of the pairs a Read opened since the latest request
	repeated bool            // asked a second time for the same tree
}

func (c *designComparison) feedback() string {
	return designComparisonText + "\n\n" + strings.Join(pairLines(c.pairs), "\n")
}

func pairLines(pairs []designPair) []string {
	var lines []string
	for _, p := range pairs {
		lines = append(lines, "approved picture: "+p.Picture, "kept capture: "+p.Capture)
	}
	return lines
}

// askComparison is the feedback that asks for the comparison of a green builder pass, "" when
// the pass goes to Review: there is nothing to compare, or the Build already sent back
// externalNoProgressPasses green trees.
func (b *Attempt) askComparison(pass verify.Pass) string {
	pairs := b.designPairs(pass)
	if len(pairs) == 0 {
		return ""
	}
	if b.DesignComparisons >= externalNoProgressPasses {
		b.Run.Event(map[string]any{"event": "design_comparison_limit", "tree": pass.Tree})
		return ""
	}
	b.DesignComparisons++
	b.design = &designComparison{pass: pass, pairs: pairs, opened: map[string]bool{}}
	return b.design.feedback()
}

// answerComparison decides what the round after a request means. answered is false when the
// round changed the tree, which is then verified as usual. Otherwise the green pass stands and
// no check runs again: the comparison counted (no feedback), is asked for once more, or stops
// the Build.
func (b *Attempt) answerComparison(c *designComparison) (pass verify.Pass, feedback string, answered bool, err error) {
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return verify.Pass{}, "", false, err
	}
	var missing []designPair
	for _, p := range c.pairs {
		if !c.opened[p.Picture] || !c.opened[p.Capture] {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		b.Run.Event(map[string]any{"event": "design_comparison", "tree": c.pass.Tree, "pairs": c.pairs})
	}
	switch {
	case tree != c.pass.Tree:
		return verify.Pass{}, "", false, nil
	case len(missing) == 0:
		return c.pass, "", true, nil
	case c.repeated:
		e := sys.Fail("candidate", "design_comparison_missing", "the builder was asked twice to compare the candidate with the approved picture and did not open both files of every pair in one round; the candidate is left in place", 1)
		e.Lines = pairLines(missing)
		return verify.Pass{}, "", false, e
	}
	c.repeated, c.opened = true, map[string]bool{}
	b.design = c
	return c.pass, c.feedback(), true, nil
}

// noteOpened marks the files of the requested comparison that an executor's Read opened. A
// relative path starts at the checkout root, and a link counts as the file it leads to.
func (b *Attempt) noteOpened(event map[string]any) {
	c := b.design
	if c == nil || event["event"] != "executor_tool" || event["name"] != "Read" || event["unanswered"] == true || toolFailed(event) {
		return
	}
	args, _ := event["arguments"].(map[string]any)
	path, _ := args["file_path"].(string)
	if path == "" {
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(b.Root, path)
	}
	read, err := os.Stat(path)
	if err != nil {
		return
	}
	for _, p := range c.pairs {
		for _, file := range []string{p.Picture, p.Capture} {
			if info, err := os.Stat(file); err == nil && os.SameFile(info, read) {
				c.opened[file] = true
			}
		}
	}
}

// toolFailed is whether an executor_tool event is of a denied, rejected or failed call.
func toolFailed(event map[string]any) bool {
	return event["denied"] == true || event["result_error"] == true || event["rejected_before_hook"] == true
}
