package build

import (
	"fmt"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/silencing"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	addedCommentsCheck      = "added-comments"
	commentsRule            = "added comments"
	commentsClosingSentence = "Delete every one of these comment lines and leave the code as it is. Do not reword, move or merge them into another comment."
)

func (b *Attempt) checkAddedComments(pass *verify.Pass) error {
	if !pass.Clean || pass.Tree == "" {
		return nil
	}
	added, err := b.addedComments(pass.Tree)
	if err != nil {
		return err
	}
	if len(added) == 0 {
		return nil
	}
	pass.Checks = append(pass.Checks, verify.CommandResult{
		Name:    addedCommentsCheck,
		Command: "silencing.AddedComments",
		Status:  1,
		Output:  formatAddedComments(project.IntentMDPath(b.Slug), added),
	})
	pass.Failing = append(pass.Failing, addedCommentsCheck)
	pass.Green = false
	return nil
}

func (b *Attempt) addedComments(tree string) ([]silencing.Comment, error) {
	perms, _ := silencing.Permissions(b.IntentText)
	return silencing.AddedComments(b.repo, b.Start, tree, silencing.Options{
		Exclude:     b.silencingExcluded(),
		Permissions: perms,
	})
}

func formatAddedComments(intentPath string, added []silencing.Comment) string {
	shown := min(len(added), silencingMaxPlaces)
	lines := make([]string, 0, shown+3)
	for _, c := range added[:shown] {
		lines = append(lines, fmt.Sprintf("%s:%d: %s", c.Path, c.Line, cutRunes(c.Text, silencingMaxCommentRunes)))
	}
	if len(added) > shown {
		lines = append(lines, fmt.Sprintf("... and %d more", len(added)-shown))
	}
	lines = append(lines, commentsClosingSentence, fmt.Sprintf("Only the approved Intent can permit them, and it cannot be changed in this Build. If it asks for these comments, do not delete them: report a blocker naming %s, with one line `This change adds comments in <path>: <reason>.` per file as the reason.", intentPath))
	return strings.Join(lines, "\n")
}

func (b *Attempt) commentPermissionNeedsRewrite(paths []string, reason string) ([]string, error) {
	pass := b.latestPass()
	if pass == nil || !slices.Contains(pass.Failing, addedCommentsCheck) || !slices.Contains(paths, project.IntentMDPath(b.Slug)) {
		return nil, nil
	}
	added, err := b.addedComments(pass.Tree)
	if err != nil {
		return nil, err
	}
	perms, _ := silencing.Permissions(reason)
	lines := strings.Split(reason, "\n")
	var out []string
	for _, p := range perms {
		if p.Rule == commentsRule && slices.ContainsFunc(added, func(c silencing.Comment) bool { return c.Path == p.Path }) {
			out = append(out, strings.TrimSpace(lines[p.Line-1]))
		}
	}
	return out, nil
}
