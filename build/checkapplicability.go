package build

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
)

// The check applicability policy: a repository opts in by committing
// .kogen/check-applicability.json and listing that exact path in the approved `protect`
// list, so the policy is covered by approval like the checks themselves. An ordinary
// whole-Intent pass then runs only the checks whose prefixes match a changed path (or that
// are always required); any changed path under no mapping at all requires every check.
// The policy never introduces checks or commands, and a file without the exact opt-in is
// inert. A missing, invalid or unbound opted-in policy is a verification error naming the
// policy, not a source of skips.

const checkApplicabilityPath = ".kogen/check-applicability.json"

// noChangedPathMatches is the recorded reason a check was skipped: no changed path matches
// its policy prefixes.
const noChangedPathMatches = "no_changed_path_matches"

// applicabilityRule is one check's policy rule: literal repository-relative path prefixes
// and/or the always-required mark. Only an always-required rule may omit prefixes.
type applicabilityRule struct {
	Prefixes       []string `json:"prefixes"`
	AlwaysRequired bool     `json:"always_required"`
}

// applicabilityOptIn is whether the configuration opts in: the exact policy path is in the
// `protect` list (and so in the approval baseline).
func applicabilityOptIn(cfg *project.Config) bool {
	return slices.Contains(cfg.Protect, checkApplicabilityPath)
}

// parseApplicabilityPolicy reads the companion JSON object: exactly one rule per configured
// check, no unknown checks or fields, and clean slash-separated relative prefixes without a
// trailing slash.
func parseApplicabilityPolicy(data string, checks []project.Check) (map[string]applicabilityRule, error) {
	rules := map[string]applicabilityRule{}
	dec := json.NewDecoder(strings.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("must be a JSON object keyed by configured check name")
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("rule key is not a check name")
		}
		if _, dup := rules[name]; dup {
			return nil, fmt.Errorf("more than one rule for check %q", name)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		rdec := json.NewDecoder(bytes.NewReader(raw))
		rdec.DisallowUnknownFields()
		var rule applicabilityRule
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return nil, fmt.Errorf("rule for check %q must be an object", name)
		}
		for _, field := range []string{"prefixes", "always_required"} {
			if bytes.Equal(bytes.TrimSpace(fields[field]), []byte("null")) {
				return nil, fmt.Errorf("rule for check %q: %s cannot be null", name, field)
			}
		}
		if err := rdec.Decode(&rule); err != nil {
			return nil, fmt.Errorf("rule for check %q: %v", name, err)
		}
		for _, p := range rule.Prefixes {
			if p == "" || p == "." || strings.ContainsRune(p, 0) || path.IsAbs(p) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") {
				return nil, fmt.Errorf("rule for check %q: prefix %q is not a clean repository-relative slash path without a trailing slash", name, p)
			}
		}
		if !rule.AlwaysRequired && len(rule.Prefixes) == 0 {
			return nil, fmt.Errorf("rule for check %q: only an always_required rule may omit prefixes", name)
		}
		rules[name] = rule
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing content after the policy object")
	}
	for _, c := range checks {
		if _, ok := rules[c.Name]; !ok {
			return nil, fmt.Errorf("no rule for configured check %q", c.Name)
		}
	}
	for name := range rules {
		if !slices.ContainsFunc(checks, func(c project.Check) bool { return c.Name == name }) {
			return nil, fmt.Errorf("rule for unknown check %q", name)
		}
	}
	return rules, nil
}

// applicabilityPolicy loads the opted-in policy from the approved base bytes: the path must
// be in the approval baseline and the base bytes must match its saved digest. nil with no
// error means the repository has no policy.
func applicabilityPolicy(s *State, repo *git.Repo, cfg *project.Config) (map[string]applicabilityRule, error) {
	if !applicabilityOptIn(cfg) {
		return nil, nil
	}
	if !slices.Contains(s.Baseline, checkApplicabilityPath) {
		return nil, fmt.Errorf("%s: the opted-in policy is not in the approval baseline", checkApplicabilityPath)
	}
	digest, ok := s.BaselineDigests[checkApplicabilityPath]
	if !ok {
		return nil, fmt.Errorf("%s: the approval records no digest for the opted-in policy", checkApplicabilityPath)
	}
	data, ok := repo.Show(s.Start, checkApplicabilityPath)
	if !ok {
		return nil, fmt.Errorf("%s: the opted-in policy is missing from the approved base", checkApplicabilityPath)
	}
	sum := sha256.Sum256([]byte(data))
	if hex.EncodeToString(sum[:]) != digest {
		return nil, fmt.Errorf("%s: the approved base bytes do not match the saved digest", checkApplicabilityPath)
	}
	rules, err := parseApplicabilityPolicy(data, cfg.Checks)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", checkApplicabilityPath, err)
	}
	return rules, nil
}

// pathUnderPrefix is the literal prefix match: the path itself or a descendant separated by
// "/", case-sensitively; not a glob or an extension.
func pathUnderPrefix(p string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

// checkSelection is the applicable subset of the configured checks for one base-to-candidate
// comparison: the required configured indices in configured order, the skipped check names in
// configured order, and the sorted changed paths that fall under no mapping at all.
type checkSelection struct {
	required []int
	skipped  []string
	unmapped []string
}

// selectApplicableChecks computes coverage over the union of all mapped prefixes. With no
// policy every configured check is required. Any unmapped changed path requires every check;
// otherwise a check is required when it is always required or a changed path matches one of
// its prefixes. An empty diff adds no path requirements.
func selectApplicableChecks(checks []project.Check, policy map[string]applicabilityRule, changed []string) checkSelection {
	all := checkSelection{required: make([]int, len(checks)), skipped: []string{}, unmapped: []string{}}
	for i := range checks {
		all.required[i] = i
	}
	if policy == nil {
		return all
	}
	for _, p := range changed {
		covered := false
		for _, rule := range policy {
			if pathUnderPrefix(p, rule.Prefixes) {
				covered = true
				break
			}
		}
		if !covered {
			all.unmapped = append(all.unmapped, p)
		}
	}
	slices.Sort(all.unmapped)
	if len(all.unmapped) > 0 {
		return all
	}
	sel := checkSelection{required: []int{}, skipped: []string{}, unmapped: []string{}}
	for i, c := range checks {
		rule := policy[c.Name]
		if rule.AlwaysRequired || slices.ContainsFunc(changed, func(p string) bool { return pathUnderPrefix(p, rule.Prefixes) }) {
			sel.required = append(sel.required, i)
		} else {
			sel.skipped = append(sel.skipped, c.Name)
		}
	}
	return sel
}

// checkApplicability selects the checks an ordinary pass on tree must run. A fresh
// correction always runs every configured check; a failed Git comparison yields no plan.
func (b *Attempt) checkApplicability(tree string) (checkSelection, error) {
	if b.freshCorrection || len(b.AllowedProtected) > 0 {
		return selectApplicableChecks(b.Config.Checks, nil, nil), nil
	}
	policy, err := applicabilityPolicy(&b.State, b.checkRepo(), b.Config)
	if err != nil {
		return checkSelection{}, err
	}
	if policy == nil {
		return selectApplicableChecks(b.Config.Checks, nil, nil), nil
	}
	changed, err := b.checkRepo().Changed(b.Start, tree)
	if err != nil {
		return checkSelection{}, err
	}
	return selectApplicableChecks(b.Config.Checks, policy, changed), nil
}

// logCheckPlan records the plan in the run log: the pass, the approved base and candidate
// tree identities, the required checks (including any valid reuse), the named skips with
// their reason, and the changed paths that forced the full suite. Lists are arrays even
// when empty.
func (b *Attempt) logCheckPlan(tree string, sel checkSelection) {
	required := make([]string, 0, len(sel.required))
	for _, i := range sel.required {
		required = append(required, b.Config.Checks[i].Name)
	}
	skipped := make([]map[string]any, 0, len(sel.skipped))
	for _, name := range sel.skipped {
		skipped = append(skipped, map[string]any{"name": name, "reason": noChangedPathMatches})
	}
	b.Run.Event(map[string]any{"event": "check_plan", "pass": b.Pass, "base": b.Start, "tree": tree,
		"required": required, "skipped": skipped, "unmapped_paths": sel.unmapped})
}

// applicableConfig is the required configuration of a recorded pass on exactly tree: the
// configured checks the policy requires for the approved base-to-tree comparison, or nil
// when the repository has no policy. An invalid or unbound policy and a failed comparison
// are errors, never a narrowed configuration.
func (s *State) applicableConfig(repo *git.Repo, tree string) (*project.Config, error) {
	cfg := s.verificationConfig()
	policy, err := applicabilityPolicy(s, repo, cfg)
	if err != nil || policy == nil {
		return nil, err
	}
	changed, err := repo.Changed(s.Start, tree)
	if err != nil {
		return nil, err
	}
	sel := selectApplicableChecks(cfg.Checks, policy, changed)
	sub := *cfg
	sub.Checks = make([]project.Check, 0, len(sel.required))
	for _, i := range sel.required {
		sub.Checks = append(sub.Checks, cfg.Checks[i])
	}
	return &sub, nil
}
