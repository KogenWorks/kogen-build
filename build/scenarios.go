package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	noScenarioCheck     = "acceptance-scenarios"
	baseAcceptanceCheck = "base-acceptance"
	modelNoteCheck      = "model-note"
	defaultModelSeed    = "1"
	defaultModelSamples = "100"
	defaultModelSteps   = "20"
)

type ScenarioProof struct {
	Tree           string `json:"tree"`
	Total          int    `json:"total"`
	PassedOnChange int    `json:"passed_on_change"`
	FailedOnBase   int    `json:"failed_on_base"`
	PassedOnBase   int    `json:"passed_on_base"`
	UnchangedQuote string `json:"unchanged_quote,omitempty"`
}

func (s *State) builderWritesScenarios() bool {
	return !slices.Contains(s.Baseline, project.FeaturePath(s.Slug))
}

func (s *State) allowsScenarioArtifact(p string) bool {
	feature := project.FeaturePath(s.Slug)
	if slices.Contains(s.Baseline, feature) {
		return false
	}
	if p == feature {
		return true
	}
	return p == project.ModelPath(s.Slug) && !slices.Contains(s.Baseline, p)
}

func (s *State) baselineWithoutScenarioArtifacts(baseline []string) []string {
	if !s.builderWritesScenarios() {
		return baseline
	}
	return slices.DeleteFunc(slices.Clone(baseline), s.allowsScenarioArtifact)
}

func scenarioCount(root, slug string) (int, error) {
	data, err := readFile(root, project.FeaturePath(slug))
	if err != nil {
		return 0, err
	}
	scenarios, err := project.ParseGherkin(string(data))
	if err != nil {
		return 0, err
	}
	return len(scenarios), nil
}

func noScenarioError(slug string) error {
	return sys.Fail("candidate", "no_scenario",
		fmt.Sprintf("%s has no scenario in %s; nothing was committed", slug, project.FeaturePath(slug)), 1)
}

func (b *Attempt) requireScenariosPresent() error {
	count, err := scenarioCount(b.Root, b.Slug)
	if err != nil || count == 0 {
		return noScenarioError(b.Slug)
	}
	return nil
}

func (b *Attempt) requireScenarios(pass verify.Pass) error {
	if b.noScenarioReason() != "" {
		return nil
	}
	if err := b.requireScenariosPresent(); err != nil {
		return err
	}
	if pass.Scenarioless || pass.Acceptance == nil || len(pass.Acceptance.Scenarios) == 0 {
		return noScenarioError(b.Slug)
	}
	return nil
}

func (b *Attempt) checkNoScenario(pass *verify.Pass) bool {
	count, err := scenarioCount(b.Root, b.Slug)
	if err == nil && count > 0 {
		return false
	}
	pass.Scenarioless = false
	pass.Acceptance = nil
	pass.Green = false
	reason := fmt.Sprintf("no scenario: %s is missing or contains no Gherkin Scenario. Write a feature file with a scenario for each numbered Acceptance line before calling finish.", project.FeaturePath(b.Slug))
	if err != nil && !os.IsNotExist(err) {
		reason = fmt.Sprintf("no scenario: %s could not be read as Gherkin (%s). Write a valid feature file with a scenario for each numbered Acceptance line before calling finish.", project.FeaturePath(b.Slug), err.Error())
	}
	pass.Checks = append(pass.Checks, verify.CommandResult{
		Name:    noScenarioCheck,
		Command: "scenarios",
		Status:  1,
		Output:  reason,
	})
	pass.Failing = append(pass.Failing, noScenarioCheck)
	return true
}

func (b *Attempt) scenarioProofLine() string {
	sp := b.ScenarioProof
	if sp == nil {
		return ""
	}
	if sp.UnchangedQuote != "" && sp.FailedOnBase == 0 {
		return fmt.Sprintf("  scenarios: %d ran, all passed on the change, 0 failed on the starting code (unchanged behaviour quoted)", sp.Total)
	}
	return fmt.Sprintf("  scenarios: %d ran, all passed on the change, %d failed on the starting code", sp.Total, sp.FailedOnBase)
}

func inferModelSpec(slug, modelText, featureText string) (*project.ModelSpec, error) {
	for _, line := range strings.Split(strings.ReplaceAll(featureText, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		lower := strings.ToLower(body)
		if strings.HasPrefix(lower, "model:") {
			value := strings.TrimSpace(body[len("model:"):])
			if spec := project.ParseModelSpec(value); spec != nil && !spec.None {
				return spec, nil
			}
		}
	}
	var invariants []string
	seed, samples, steps := defaultModelSeed, defaultModelSamples, defaultModelSteps
	for _, line := range strings.Split(strings.ReplaceAll(modelText, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "//") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(trimmed, "//"))
		key, val, ok := strings.Cut(body, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		switch key {
		case "invariant", "invariants":
			for _, part := range strings.Split(val, ",") {
				if name := strings.TrimSpace(part); name != "" && !slices.Contains(invariants, name) {
					invariants = append(invariants, name)
				}
			}
		case "seed":
			seed = val
		case "samples":
			samples = val
		case "steps":
			steps = val
		}
	}
	if len(invariants) == 0 {
		return nil, fmt.Errorf("%s declares no invariant; add a line '// invariant: <name>' in %s", project.ModelPath(slug), project.ModelPath(slug))
	}
	return &project.ModelSpec{
		Path:       project.ModelPath(slug),
		Invariants: invariants,
		Seed:       seed,
		Samples:    samples,
		Steps:      steps,
	}, nil
}

func (s *State) effectiveModel(model *project.ModelSpec) *project.ModelSpec {
	if model != nil && !model.None {
		return model
	}
	modelText, err := readFile(s.Root, project.ModelPath(s.Slug))
	if err != nil {
		return model
	}
	featureText, _ := readFile(s.Root, project.FeaturePath(s.Slug))
	spec, err := inferModelSpec(s.Slug, string(modelText), string(featureText))
	if err != nil || spec == nil {
		return model
	}
	return spec
}

func featureExplainsNoModel(featureText string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(featureText, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		lower := strings.ToLower(body)
		if !strings.Contains(lower, "model") && !strings.Contains(lower, "quint") {
			continue
		}
		if len(body) > len("model") {
			return true
		}
	}
	return false
}

func (b *Attempt) checkBuilderModel(ctx context.Context, pass *verify.Pass) error {
	if !b.builderWritesScenarios() || b.model == nil || !b.model.None {
		return nil
	}
	if !pass.Clean || pass.Tree == "" {
		return nil
	}
	featureText, _ := readFile(b.Root, project.FeaturePath(b.Slug))
	modelText, err := readFile(b.Root, project.ModelPath(b.Slug))
	if err != nil {
		if featureExplainsNoModel(string(featureText)) {
			return nil
		}
		pass.Green = false
		pass.Failing = append(pass.Failing, modelNoteCheck)
		pass.Checks = append(pass.Checks, verify.CommandResult{
			Name:    modelNoteCheck,
			Command: "model",
			Status:  1,
			Output: fmt.Sprintf("No Quint model found at %s and %s has no comment explaining why there is none. If the request has state, order or concurrency, write %s with '// invariant: <name>'. Otherwise add a comment line in %s explaining why there is no model (for example '# model: none — stateless change with no ordering or concurrency').",
				project.ModelPath(b.Slug), project.FeaturePath(b.Slug), project.ModelPath(b.Slug), project.FeaturePath(b.Slug)),
		})
		return nil
	}
	spec, err := inferModelSpec(b.Slug, string(modelText), string(featureText))
	if err != nil {
		pass.Model = verify.ModelResult{State: "failed", Problems: []string{err.Error()}}
		pass.Green = false
		pass.Failing = append(pass.Failing, "model")
		pass.Checks = append(pass.Checks, verify.CommandResult{
			Name:    "model",
			Command: "quint",
			Status:  1,
			Output:  err.Error(),
		})
		return nil
	}
	scratch := sys.TmpPath("kogen-model")
	defer os.RemoveAll(scratch)
	if _, err := b.repo.MaterializeOnBase(b.Start, pass.Tree, scratch); err != nil {
		return err
	}
	res, err := verify.CheckModel(ctx, b.s, scratch, b.deps.Tools, spec, nil, b.Run)
	if err != nil {
		return err
	}
	pass.Model = res
	if res.Failed() {
		pass.Green = false
		pass.Failing = append(pass.Failing, "model")
		pass.Checks = append(pass.Checks, verify.CommandResult{
			Name:    "model",
			Command: "quint " + spec.Path,
			Status:  1,
			Output:  strings.Join(res.Problems, "\n"),
		})
	}
	return nil
}

func normalizeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func requestBody(intentText string) string {
	normalized := strings.ReplaceAll(intentText, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "## Request" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return normalized
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

var unchangedBehaviourPhrases = []string{
	"behaviour must stay",
	"behavior must stay",
	"behaviour must not change",
	"behavior must not change",
	"behaviour stays",
	"behavior stays",
	"behaviour remains",
	"behavior remains",
	"stays as it is",
	"stay as it is",
	"remain unchanged",
	"remains unchanged",
	"must not change",
	"no behaviour change",
	"no behavior change",
	"without changing behaviour",
	"without changing behavior",
	"preserve behaviour",
	"preserve behavior",
	"same behaviour",
	"same behavior",
	"pure restructuring",
	"pure refactor",
	"unchanged behaviour",
	"unchanged behavior",
}

func containsUnchangedBehaviourPhrase(s string) bool {
	lower := strings.ToLower(s)
	for _, phrase := range unchangedBehaviourPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func quotedSegments(line string) []string {
	var out []string
	pairs := [][2]rune{{'"', '"'}, {'\'', '\''}, {'“', '”'}}
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		for _, p := range pairs {
			if runes[i] == p[0] {
				for j := i + 1; j < len(runes); j++ {
					if runes[j] == p[1] {
						if seg := strings.TrimSpace(string(runes[i+1 : j])); seg != "" {
							out = append(out, seg)
						}
						i = j
						break
					}
				}
				break
			}
		}
	}
	return out
}

func featureQuotesUnchangedBehaviour(featureText, intentText string) (string, bool) {
	reqNorm := strings.ToLower(normalizeSpaces(requestBody(intentText)))
	for _, line := range strings.Split(strings.ReplaceAll(featureText, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		comment := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		candidates := quotedSegments(comment)
		if _, after, ok := strings.Cut(comment, ":"); ok {
			if seg := strings.TrimSpace(after); seg != "" {
				candidates = append(candidates, seg)
			}
		}
		for _, q := range candidates {
			qNorm := strings.ToLower(normalizeSpaces(q))
			if qNorm == "" || !containsUnchangedBehaviourPhrase(qNorm) {
				continue
			}
			if strings.Contains(reqNorm, qNorm) {
				return normalizeSpaces(q), true
			}
		}
	}
	return "", false
}

func (b *Attempt) overlayScenarioFiles(scratch, tree string) error {
	changed, err := changedBetween(b.repo, b.Start, tree)
	if err != nil {
		return err
	}
	feature := project.FeaturePath(b.Slug)
	stepsDir := ""
	if b.Config.Acceptance != nil {
		stepsDir = strings.TrimSuffix(filepath.ToSlash(b.Config.Acceptance.StepsDir), "/")
	}
	for _, p := range changed {
		if p != feature && (stepsDir == "" || !strings.HasPrefix(p, stepsDir+"/")) {
			continue
		}
		dst := filepath.Join(scratch, filepath.FromSlash(p))
		src := filepath.Join(b.Root, filepath.FromSlash(p))
		info, err := os.Stat(src)
		if os.IsNotExist(err) {
			if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

func (b *Attempt) checkBaseScenarios(ctx context.Context, pass *verify.Pass) error {
	if !b.builderWritesScenarios() || b.Config.Acceptance == nil {
		return nil
	}
	if !pass.Clean || pass.Tree == "" || pass.Acceptance == nil || pass.Acceptance.Status != 0 {
		return nil
	}
	total := len(pass.Acceptance.Scenarios)
	if total == 0 || pass.Acceptance.Passed != total {
		return nil
	}
	dir, err := os.MkdirTemp("", "kogen-base-acc-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	scratch := filepath.Join(dir, "checkout")
	baseTree, err := b.repo.Resolve(b.Start + "^{tree}")
	if err != nil {
		return err
	}
	if _, err := b.repo.MaterializeOnBase(b.Start, baseTree, scratch); err != nil {
		return err
	}
	if err := b.overlayScenarioFiles(scratch, pass.Tree); err != nil {
		return err
	}
	ready := &verify.Readiness{Root: b.Root, Repo: b.repo, Config: b.Config, Tools: b.deps.Tools}
	if err := ready.Setup(ctx, b.s, scratch, false); err != nil {
		return err
	}
	runCtx := ctx
	if a := b.Config.Acceptance; a.TimeoutExplicit && a.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, a.Timeout)
		defer cancel()
	}
	baseAcc, baseErr := verify.RunAcceptance(runCtx, b.s, scratch, b.deps.Tools, b.Slug, b.Config.Acceptance.Run,
		filepath.Join(dir, "report", "report.ndjson"), nil, nil)
	if stop := b.s.Err(); stop != nil {
		return stop
	}
	if stop := ctx.Err(); stop != nil {
		return stop
	}
	passedOnBase, failedOnBase := 0, 0
	for _, s := range baseAcc.Scenarios {
		if s.Status == "passed" {
			passedOnBase++
		} else {
			failedOnBase++
		}
	}
	if baseErr != nil && failedOnBase == 0 && passedOnBase == 0 {
		failedOnBase = total
	}
	allPassedOnBase := baseErr == nil && len(baseAcc.Problems) == 0 && len(baseAcc.Scenarios) == total && passedOnBase == total && failedOnBase == 0
	proof := &ScenarioProof{
		Tree:           pass.Tree,
		Total:          total,
		PassedOnChange: pass.Acceptance.Passed,
		FailedOnBase:   failedOnBase,
		PassedOnBase:   passedOnBase,
	}
	if allPassedOnBase {
		featureText, _ := readFile(b.Root, project.FeaturePath(b.Slug))
		if quote, ok := featureQuotesUnchangedBehaviour(string(featureText), b.IntentText); ok {
			proof.UnchangedQuote = quote
		} else {
			pass.Green = false
			pass.Failing = append(pass.Failing, baseAcceptanceCheck)
			pass.Checks = append(pass.Checks, verify.CommandResult{
				Name:    baseAcceptanceCheck,
				Command: b.Config.Acceptance.Run,
				Status:  1,
				Output: fmt.Sprintf("All %d scenario(s) already passed on the starting code (%s), so they do not satisfy the Build. Repair the scenarios in %s so they drive the product as a user does and at least one fails on the starting code. If the request says behaviour must not change (a pure restructuring), quote that sentence verbatim in a # comment in %s.",
					total, short(b.Start), project.FeaturePath(b.Slug), project.FeaturePath(b.Slug)),
			})
		}
	}
	b.ScenarioProof = proof
	b.Run.Event(map[string]any{
		"event":            "base_acceptance",
		"start":            b.Start,
		"tree":             pass.Tree,
		"total":            total,
		"passed_on_change": pass.Acceptance.Passed,
		"failed_on_base":   failedOnBase,
		"passed_on_base":   passedOnBase,
		"unchanged_quote":  proof.UnchangedQuote,
	})
	return nil
}
