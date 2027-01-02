package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	lastingSpecCheck   = "lasting-spec"
	stepUsageCheck     = "step-files-used"
	lastingSpecDir     = "spec/"
	noObservablePrefix = "no observable change:"
	noFeatureText      = "Feature: Step definitions alone\n"
)

func noObservableReason(featureText string) string {
	if scenarios, err := project.ParseGherkin(featureText); err == nil && len(scenarios) > 0 {
		return ""
	}
	reason := ""
	for _, line := range strings.Split(featureText, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Scenario") || strings.HasPrefix(trimmed, "Example") {
			return ""
		}
		comment, isComment := strings.CutPrefix(trimmed, "#")
		if !isComment {
			continue
		}
		comment = strings.TrimSpace(comment)
		if len(comment) > len(noObservablePrefix) && strings.EqualFold(comment[:len(noObservablePrefix)], noObservablePrefix) {
			reason = strings.TrimSpace(comment[len(noObservablePrefix):])
		}
	}
	return reason
}

func (s *State) noScenarioReason() string {
	if !s.builderWritesScenarios() {
		return ""
	}
	text, err := readFile(s.Root, project.FeaturePath(s.Slug))
	if err != nil {
		return ""
	}
	return noObservableReason(string(text))
}

func (b *Attempt) lastingSpecSection() string {
	steps := ""
	if b.Config.Acceptance != nil {
		steps = strings.TrimSuffix(filepath.ToSlash(b.Config.Acceptance.StepsDir), "/")
	}
	return "The commit leaves out .kogen/intents. Land the scenarios of every change a person or caller can observe as feature files under spec/ (create it if missing), with their steps in " + steps + ", and have a configured project check run them. " +
		"A scenario that changes or ends an earlier promise updates or removes that one; never add a second beside it. Update the spec/ model where its state or order rules change. Every step file you add or change must be used by a feature file in the repository.\n" +
		"If nothing observable changes (for example a moved version pin), write no scenario anywhere: put only `# " + noObservablePrefix + " <reason>` in " + project.FeaturePath(b.Slug) + ".\n"
}

func failCheck(pass *verify.Pass, name, command, output string) {
	pass.Green = false
	pass.Failing = append(pass.Failing, name)
	pass.Checks = append(pass.Checks, verify.CommandResult{Name: name, Command: command, Status: 1, Output: output})
}

func (b *Attempt) owesLastingScenarios() bool {
	if b.Config.Acceptance == nil || b.Proven != nil || !review.IsRequestIntent(b.IntentText) {
		return false
	}
	if !b.builderWritesScenarios() || b.pureRemoval() || b.noScenarioReason() != "" {
		return false
	}
	return b.ScenarioProof == nil || b.ScenarioProof.UnchangedQuote == ""
}

func isLastingFeature(p string) bool {
	return strings.HasPrefix(p, lastingSpecDir) && strings.HasSuffix(p, ".feature")
}

func isRepositoryFeature(p string) bool {
	return strings.HasSuffix(p, ".feature") && !strings.HasPrefix(p, ".kogen/")
}

func (b *Attempt) checkLandingSpec(ctx context.Context, pass *verify.Pass) error {
	if b.Config.Acceptance == nil || !pass.Clean || pass.Tree == "" {
		return nil
	}
	tree, err := treeWithoutIntentDir(b.repo, pass.Tree, b.Slug)
	if err != nil {
		return err
	}
	changed, err := changedBetween(b.repo, b.Start, tree)
	if err != nil {
		return err
	}
	if b.owesLastingScenarios() && !slices.ContainsFunc(changed, isLastingFeature) {
		failCheck(pass, lastingSpecCheck, "spec",
			"no lasting scenario: the commit adds, changes or removes no feature file under spec/. Put this change's scenarios there (update the one it changes, do not add a second). If nothing observable changes, write only `# "+noObservablePrefix+" <reason>` in "+project.FeaturePath(b.Slug)+".")
	}
	return b.checkStepFilesUsed(ctx, pass, tree, changed)
}

type stepUsage struct {
	defining map[string]bool
	used     map[string]bool
}

type featureRun struct {
	stepUsage
	status int
	output string
}

func (b *Attempt) treeFiles(tree string) ([]string, error) {
	out, err := b.repo.OK("ls-tree", "-r", "--name-only", "-z", tree)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(strings.Split(out, "\x00"), func(p string) bool { return p == "" }), nil
}

func (b *Attempt) checkStepFilesUsed(ctx context.Context, pass *verify.Pass, tree string, changed []string) error {
	stepsDir := strings.TrimSuffix(filepath.ToSlash(b.Config.Acceptance.StepsDir), "/")
	if stepsDir == "" {
		return nil
	}
	files, err := b.treeFiles(tree)
	if err != nil {
		return err
	}
	startFiles, err := b.treeFiles(b.Start)
	if err != nil {
		return err
	}
	changedSteps := map[string]bool{}
	for _, p := range changed {
		if strings.HasPrefix(p, stepsDir+"/") && slices.Contains(files, p) {
			changedSteps[p] = true
		}
	}
	var endedFeatures []string
	for _, p := range changed {
		if isRepositoryFeature(p) && slices.Contains(startFiles, p) {
			endedFeatures = append(endedFeatures, p)
		}
	}
	if len(changedSteps) == 0 && len(endedFeatures) == 0 {
		return nil
	}

	targets := maps.Clone(changedSteps)
	var baseUsed map[string]bool
	if len(endedFeatures) > 0 {
		if baseUsed, err = b.usedAtStart(ctx, endedFeatures); err != nil {
			return b.failOnBrokenRun(pass, err)
		}
		maps.Copy(targets, baseUsed)
	}

	var features, others []string
	for _, p := range files {
		switch {
		case !isRepositoryFeature(p):
		case slices.Contains(changed, p):
			features = append(features, p)
		default:
			others = append(others, p)
		}
	}
	changedCount := len(features)
	features = append(features, others...)
	if len(features) == 0 {
		features = []string{""}
	}

	total := stepUsage{defining: map[string]bool{}, used: map[string]bool{}}
	var lasting []string
	scratch, err := os.MkdirTemp("", "kogen-steps-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	for i, feature := range features {
		if i >= changedCount && i > 0 && len(unusedStepFiles(targets, total)) == 0 {
			break
		}
		result, err := b.runFeature(ctx, b.Root, filepath.Join(scratch, strconv.Itoa(i)), feature)
		if err != nil {
			return b.failOnBrokenRun(pass, err)
		}
		maps.Copy(total.defining, result.defining)
		maps.Copy(total.used, result.used)
		usesChangedStep := slices.ContainsFunc(slices.Collect(maps.Keys(result.used)), func(p string) bool { return changedSteps[p] })
		if isLastingFeature(feature) && slices.Contains(changed, feature) && usesChangedStep {
			lasting = append(lasting, feature)
		}
	}
	if unused := unusedStepFiles(targets, total); len(unused) > 0 {
		failCheck(pass, stepUsageCheck, b.Config.Acceptance.Run,
			"step files that no feature file in the repository uses: "+strings.Join(unused, ", ")+". Add their scenarios to a feature file under spec/, or remove the step files.")
	}
	if len(lasting) == 0 {
		return nil
	}
	return b.checkInFreshCheckout(ctx, pass, tree, lasting)
}

func (b *Attempt) failOnBrokenRun(pass *verify.Pass, err error) error {
	var broken *brokenRun
	if !errors.As(err, &broken) {
		return err
	}
	failCheck(pass, stepUsageCheck, b.Config.Acceptance.Run, broken.Error())
	return nil
}

func (b *Attempt) usedAtStart(ctx context.Context, features []string) (map[string]bool, error) {
	used := map[string]bool{}
	startTree, err := b.repo.Resolve(b.Start + "^{tree}")
	if err != nil {
		return nil, err
	}
	err = b.inFreshCheckout(ctx, startTree, func(checkout, scratch string) error {
		for i, feature := range features {
			result, err := b.runFeature(ctx, checkout, filepath.Join(scratch, strconv.Itoa(i)), feature)
			if err != nil {
				return err
			}
			maps.Copy(used, result.used)
		}
		return nil
	})
	return used, err
}

func (b *Attempt) checkInFreshCheckout(ctx context.Context, pass *verify.Pass, tree string, features []string) error {
	var red []string
	err := b.inFreshCheckout(ctx, tree, func(checkout, scratch string) error {
		for i, feature := range features {
			result, err := b.runFeature(ctx, checkout, filepath.Join(scratch, strconv.Itoa(i)), feature)
			if err != nil {
				return err
			}
			if result.status != 0 {
				red = append(red, feature+" fails in a fresh checkout of the commit:\n"+result.output)
			}
		}
		return nil
	})
	if err != nil {
		return b.failOnBrokenRun(pass, err)
	}
	if len(red) > 0 {
		failCheck(pass, lastingSpecCheck, b.Config.Acceptance.Run, verify.Cap(strings.Join(red, "\n")))
	}
	return nil
}

func unusedStepFiles(targets map[string]bool, usage stepUsage) []string {
	var unused []string
	for p := range targets {
		if usage.defining[p] && !usage.used[p] {
			unused = append(unused, p)
		}
	}
	slices.Sort(unused)
	return unused
}

type brokenRun struct{ feature, output string }

func (e *brokenRun) Error() string {
	return "the acceptance command wrote no readable report for " + e.feature + ":\n" + e.output
}

func (b *Attempt) inFreshCheckout(ctx context.Context, tree string, use func(checkout, scratch string) error) (err error) {
	dir, err := os.MkdirTemp("", "kogen-spec-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	checkout := filepath.Join(dir, "checkout")
	if _, err := b.repo.MaterializeOnBase(b.Start, tree, checkout); err != nil {
		return err
	}
	ready := &verify.Readiness{Root: b.Root, Repo: b.repo, Config: b.Config, Tools: b.deps.Tools}
	if err := ready.Setup(ctx, b.s, checkout, false); err != nil {
		return err
	}
	return use(checkout, filepath.Join(dir, "runs"))
}

func (b *Attempt) runFeature(ctx context.Context, root, runDir, feature string) (featureRun, error) {
	if err := ctx.Err(); err != nil {
		return featureRun{}, err
	}
	captures := filepath.Join(runDir, "captures")
	if err := os.MkdirAll(captures, 0o755); err != nil {
		return featureRun{}, err
	}
	featurePath := feature
	if feature == "" {
		featurePath = filepath.Join(runDir, "none.feature")
		if err := os.WriteFile(featurePath, []byte(noFeatureText), 0o644); err != nil {
			return featureRun{}, err
		}
	}
	report := filepath.Join(runDir, "report.ndjson")
	env := maps.Clone(toolEnv(b.deps.Tools))
	if env == nil {
		env = map[string]string{}
	}
	env["KOGEN_ACCEPTANCE_FEATURES"] = featurePath
	env["KOGEN_ACCEPTANCE_REPORT"] = report
	env["KOGEN_CAPTURE_DIR"] = captures
	options := sys.Options{Env: env, KillGroupOnExit: true}
	if a := b.Config.Acceptance; a.TimeoutExplicit {
		options.Timeout = a.Timeout
	}
	res, err := b.s.Run(b.Config.Acceptance.Run, root, options)
	if err != nil {
		return featureRun{}, err
	}
	if err := b.s.Err(); err != nil {
		return featureRun{}, err
	}
	broken := func(output string) error { return &brokenRun{feature: featurePath, output: output} }
	data, err := os.ReadFile(report)
	if errors.Is(err, fs.ErrNotExist) {
		return featureRun{}, broken(verify.Cap(res.Output))
	}
	if err != nil {
		return featureRun{}, err
	}
	usage, err := readStepUsage(data, root)
	if err != nil {
		return featureRun{}, broken(err.Error())
	}
	return featureRun{stepUsage: usage, status: res.Status, output: verify.Cap(res.Output)}, nil
}

func readStepUsage(report []byte, root string) (stepUsage, error) {
	usage := stepUsage{defining: map[string]bool{}, used: map[string]bool{}}
	definedIn := map[string]string{}
	var referenced []string
	decoder := json.NewDecoder(bytes.NewReader(report))
	for decoder.More() {
		var message struct {
			StepDefinition *struct {
				ID              string `json:"id"`
				SourceReference struct {
					URI string `json:"uri"`
				} `json:"sourceReference"`
			} `json:"stepDefinition"`
			TestCase *struct {
				TestSteps []struct {
					StepDefinitionIDs []string `json:"stepDefinitionIds"`
				} `json:"testSteps"`
			} `json:"testCase"`
		}
		if err := decoder.Decode(&message); err != nil {
			return usage, err
		}
		if d := message.StepDefinition; d != nil {
			uri := d.SourceReference.URI
			if filepath.IsAbs(uri) {
				resolved, err := filepath.EvalSymlinks(root)
				if err != nil {
					return usage, err
				}
				if uri, err = filepath.Rel(resolved, uri); err != nil {
					return usage, err
				}
			}
			definedIn[d.ID] = path.Clean(filepath.ToSlash(uri))
		}
		if c := message.TestCase; c != nil {
			for _, step := range c.TestSteps {
				referenced = append(referenced, step.StepDefinitionIDs...)
			}
		}
	}
	for _, file := range definedIn {
		usage.defining[file] = true
	}
	for _, id := range referenced {
		if file, ok := definedIn[id]; ok {
			usage.used[file] = true
		}
	}
	return usage, nil
}
