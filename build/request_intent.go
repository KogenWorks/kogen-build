package build

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-review/review"
)

const workingRules = `Change the current implementation and its owning tests in place; add the tests the Intent asks for and remove code the change retires. Run the affected tests before you finish; Kogen runs every configured check after you.`

func requestIntent(text string) bool {
	return review.IsRequestIntent(text)
}

func (s *State) requestOnly() bool {
	if !requestIntent(s.IntentText) || !featureAbsent(s.Root, s.Slug) {
		return false
	}
	intent, err := stateIntent(s)
	return err == nil && len(intent.Acceptance) == 0
}

func (s *State) scenarioless() bool {
	return s.requestOnly() || s.pureRemoval()
}

func (b *Attempt) requestBrief(authority string, checks []string, acceptanceLine, transition string, baseline []string) executor.Brief {
	fence := "```"
	for strings.Contains(b.intent.Text, fence) {
		fence += "`"
	}
	intentBody := strings.TrimSuffix(b.intent.Text, "\n") + "\n"
	stable := "# Intent: " + b.intent.Title + "\n\n" +
		fence + "markdown\n" + intentBody + fence + "\n\n" +
		authority + "\n" +
		b.State.Navigation() + "\n" +
		"# Configured commands\n\n" +
		"setup: " + inspectStrings(b.Config.Setup) + "\n" +
		"fix (run once after each of your rounds): " + inspectStrings(b.Config.Fix) + "\n" +
		"checks: " + strings.Join(checks, "; ") + "\n" +
		acceptanceLine +
		transition +
		"# Protected paths (never edit)\n\n" + strings.Join(baseline, "\n") + "\n\n" +
		"# Working rules\n\n" + workingRules + " " + silencingNotice + "\n\n" +
		sharedSupportNotice + "\n\n" + b.historyNotice() + "\n\n"
	return executor.Brief{Stable: stable, Dynamic: b.baselineText(), Lean: true}
}

func openingBlocks(brief executor.Brief) []any {
	blocks := provider.ContractBlocks(brief.Stable, brief.Dynamic)
	if brief.Dynamic == "" {
		return blocks[:1]
	}
	return blocks
}

func goalIntent(brief executor.Brief) string {
	if brief.Lean {
		return strings.TrimSpace(brief.Stable + "\n\n" + brief.Dynamic)
	}
	return brief.Dynamic
}

type validPackageFacts struct {
	CheckoutID   string   `json:"checkout_id"`
	Paths        []string `json:"paths"`
	SHA256       string   `json:"sha256"`
	PackageState string   `json:"package_state"`
}

func writeValidPackageFacts(root, slug string, cfg *project.Config) error {
	paths, err := project.Baseline(root, slug, cfg)
	if err != nil {
		return err
	}
	paths = slices.Clone(paths)
	slices.Sort(paths)
	checkout, err := project.Checkout(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".kogen/local/packages")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	return project.WriteJSONAtomic(filepath.Join(dir, slug+".json"), validPackageFacts{
		CheckoutID:   checkout.ID,
		Paths:        paths,
		SHA256:       project.Hash(root, paths),
		PackageState: "valid",
	})
}
