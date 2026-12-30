package build

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-executor/agent"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// CorrectionPlan is a model-free observation of the corrected-candidate continuation of a Build
// that stopped as no_progress: the saved candidate tree, the checkout's proposed corrected tree
// and the paths between them, bound to the original Build's custody. It is evidence, not
// authority; ExecuteCorrection re-observes and requires an exact match before any effect.
type CorrectionPlan struct {
	BuildID            string   `json:"build_id"`
	Slug               string   `json:"slug"`
	Root               string   `json:"root"`
	Start              string   `json:"start"`
	Stage              string   `json:"stage"`
	HeldReason         string   `json:"held_reason"`
	CheckpointSHA256   string   `json:"checkpoint_sha256"`
	ApprovalSHA256     string   `json:"approval_sha256"`
	ContractSHA256     string   `json:"contract_sha256"`
	SavedCandidateTree string   `json:"saved_candidate_tree"`
	CorrectedTree      string   `json:"corrected_tree"`
	ChangedPaths       []string `json:"changed_paths"`
}

// runOutcome is the outcome recorded in a run's result.json ("" when absent or unreadable).
func runOutcome(root, id string) string {
	raw, err := readBounded(filepath.Join(root, ".kogen/local/runs", id, "result.json"))
	if err != nil {
		return ""
	}
	v, err := decodeJSONNumbers(raw)
	if err != nil {
		return ""
	}
	m, _ := v.(map[string]any)
	if m == nil {
		return ""
	}
	s, _ := m["outcome"].(string)
	return s
}

// observeCorrection runs the single native preflight in correction mode and records the plan.
// Known saved identities are filled even when the preflight refuses; HeldReason then holds the
// refusal detail and the returned error is that same structured refusal.
func (in ResumeInput) observeCorrection(ctx context.Context, s *sys.Session, repo *git.Repo, gitEnv []string) (CorrectionPlan, resumeEvidence, error) {
	p := CorrectionPlan{BuildID: in.ID, Root: repo.Dir, ChangedPaths: []string{}}
	evidence := resumeEvidence{gitEnv: gitEnv, correction: true}
	err := resumePreflight(ctx, s, in, repo, &evidence)
	p.HeldReason = continuationDetail(err)
	if evidence.raw != nil {
		p.CheckpointSHA256 = core.HashHex(evidence.raw)
	}
	b := evidence.b
	if b == nil {
		return p, evidence, err
	}
	p.Slug, p.Start, p.Stage = b.Slug, b.Start, b.Continuation.Stage
	p.SavedCandidateTree = evidence.doc.Candidate
	p.CorrectedTree = evidence.candidate
	if evidence.changed != nil {
		p.ChangedPaths = evidence.changed
	}
	saved, _ := decodeBase64(evidence.doc.Approval)
	p.ApprovalSHA256 = core.HashHex(saved)
	var approval struct {
		SHA256 string `json:"sha256"`
	}
	_ = json.Unmarshal(saved, &approval)
	p.ContractSHA256 = approval.SHA256
	return p, evidence, err
}

// PrepareCorrection observes the corrected-candidate continuation without running models,
// checks, provider requests, checkout writes or a commit. It returns the plan even on refusal.
func (in ResumeInput) PrepareCorrection(ctx context.Context, s *sys.Session) (CorrectionPlan, error) {
	repo, err := git.OpenReadOnly(in.Project, s.Env)
	if err != nil {
		return CorrectionPlan{BuildID: in.ID, ChangedPaths: []string{}, HeldReason: continuationDetail(err)}, err
	}
	view, cleanup, err := privateResumeRepo(repo)
	if err != nil {
		return CorrectionPlan{BuildID: in.ID, ChangedPaths: []string{}, HeldReason: continuationDetail(err)}, err
	}
	defer cleanup()
	p, _, err := in.observeCorrection(ctx, s, repo.Observing(), view)
	return p, err
}

// ExecuteCorrection takes the ordinary Build lock, re-observes everything and refuses before any
// effect unless the re-observed plan equals plan exactly. It then starts one new run bound to the
// original Build and runs fresh setup, the whole original acceptance and configured checks, a
// fresh independent review, verification of any review repair, and the commit. It returns the
// phase exit code (0 landed, 1 refusal or stop) and an error for a refusal or stop.
func (in ResumeInput) ExecuteCorrection(ctx context.Context, s *sys.Session, plan CorrectionPlan) (int, error) {
	var b *Attempt
	err := in.executeCorrection(ctx, s, plan, &b)
	exit, resultErr := conclude(s, &b, err)
	recordOutcome(in.Outcome, b, err)
	// Unlike Resume, whose stop is reported on stdout with a nil error, the correction reports
	// an error for a refusal or stop as well.
	if resultErr == nil && err != nil {
		resultErr = err
	}
	return exit, resultErr
}

func (in ResumeInput) executeCorrection(ctx context.Context, s *sys.Session, plan CorrectionPlan, out **Attempt) error {
	repo, err := git.Open(in.Project, s.Env)
	if err != nil {
		return err
	}
	lock, err := git.AcquireBuild(repo.Dir, s)
	if err != nil {
		return err
	}
	defer lock.Release()
	view, cleanup, err := privateResumeRepo(repo)
	if err != nil {
		return err
	}
	defer cleanup()
	observed, evidence, err := in.observeCorrection(ctx, s, repo.Observing(), view)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(plan, observed) {
		return refuse(in.ID, "correction plan changed", "")
	}
	// Earlier check results cannot authorize the fresh correction pass.
	evidence.b.CheckResults = nil
	evidence.b.freshCorrection = true
	if evidence.forgiven && evidence.b.LastPass != nil {
		evidence.b.LastPass.Green = false
	}
	agent.ApplyBuildReview(in.Deps.Client)
	if err := startResumedRun(s, in, repo, evidence, out); err != nil {
		return err
	}
	evidence.b.Run.Event(map[string]any{
		"event":                "correction",
		"parent":               in.ID,
		"saved_candidate_tree": plan.SavedCandidateTree,
		"corrected_tree":       plan.CorrectedTree,
		"changed_paths":        plan.ChangedPaths,
	})
	return evidence.b.runCorrection(ctx)
}

// runCorrection drives the corrected tree through fresh setup, the whole original acceptance and
// configured checks, a fresh independent review, verification of any review repair, and the
// commit. It never starts a builder round: a red corrected candidate stops the continuation
// instead of re-entering the builder, because the correction is the external authorized work.
func (b *Attempt) runCorrection(ctx context.Context) error {
	if err := b.repo.CheckCommitMsg(b.s, b.intent.Title, b.Slug); err != nil {
		return err
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	if err := b.readiness().Setup(ctx, b.s, b.Root, false); err != nil {
		return err
	}
	if err := verify.RequireTools(b.s, b.deps.Tools, b.Root, b.Config, true); err != nil {
		return err
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	if err := provider.RequireLogin(b.s.Getenv("HOME"), buildRoles(b.Config)); err != nil {
		return err
	}
	feedback, landed, err := route.Cycle(ctx, steps{b}, false)
	if err != nil {
		return err
	}
	if !landed {
		return sys.Fail("verification", "correction_red",
			"the corrected candidate failed fresh verification and stays uncommitted:\n"+feedback, 1)
	}
	return nil
}
