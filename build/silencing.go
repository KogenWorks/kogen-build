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
	addedSilencingCheck      = "added-silencing"
	silencingMaxPlaces       = 40
	silencingMaxCommentRunes = 160
	silencingClosingSentence = "Repair the code that the check reports and remove the silencing comment. Only the approved Intent can permit one, and it cannot be changed in this Build."
)

// checkAddedSilencing compares the Build's start commit with the candidate tree via
// silencing.Compare, excluding protected baseline files (including approved replacements),
// and honoring only permissions parsed from the frozen approved Intent text. When anything
// unpermitted is found, it appends one failing added-silencing check to pass and marks pass red.
func (b *Attempt) checkAddedSilencing(pass *verify.Pass) error {
	if !pass.Clean || pass.Tree == "" {
		return nil
	}
	perms, _ := silencing.Permissions(b.IntentText)
	res, err := silencing.Compare(b.repo, b.Start, pass.Tree, silencing.Options{
		Exclude:     b.silencingExcluded(),
		Permissions: perms,
	})
	if err != nil {
		return err
	}
	if len(res.Rises) == 0 && len(res.Configs) == 0 {
		return nil
	}
	pass.Checks = append(pass.Checks, verify.CommandResult{
		Name:    addedSilencingCheck,
		Command: "silencing.Compare",
		Status:  1,
		Output:  formatSilencingResult(res),
	})
	pass.Failing = append(pass.Failing, addedSilencingCheck)
	pass.Green = false
	return nil
}

func (b *Attempt) silencingExcluded() []string {
	out := slices.Clone(b.Excluded)
	out = append(out, b.Baseline...)
	if b.protected != nil {
		for p := range b.protected.replacements {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	if !slices.Contains(out, project.LocalModelsPath) {
		out = append(out, project.LocalModelsPath)
	}
	return out
}

func formatSilencingResult(res silencing.Result) string {
	var places []string
	for _, rise := range res.Rises {
		for _, file := range rise.Files {
			for _, m := range file.Markers {
				places = append(places, fmt.Sprintf("%s:%d: %s %s", file.Path, m.Line, m.Rule, cutRunes(m.Text, silencingMaxCommentRunes)))
			}
		}
	}
	for _, cfg := range res.Configs {
		places = append(places, cfg.Path)
	}
	total := len(places)
	shown := min(total, silencingMaxPlaces)
	lines := make([]string, 0, shown+2)
	lines = append(lines, places[:shown]...)
	if total > silencingMaxPlaces {
		lines = append(lines, fmt.Sprintf("... and %d more", total-silencingMaxPlaces))
	}
	lines = append(lines, silencingClosingSentence)
	return strings.Join(lines, "\n")
}

func isSyntheticCheck(name string) bool {
	return name == addedSilencingCheck || name == addedCommentsCheck
}

func cutRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
