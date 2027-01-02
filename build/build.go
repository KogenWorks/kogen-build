package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/agent"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// Input is one `kogen intent build <slug>`.
type Input struct {
	Deps
	// Project is a directory inside the project's repository.
	Project string
	Slug    string
	// Context is the optional diagnostic data of `--context <file>`, already read.
	Context *Diagnostic
}

// ResumeInput is one `kogen intent resume <build-id>`.
type ResumeInput struct {
	Deps
	Project string
	ID      string
}

// Attempt is a Build in progress: its checkpointed state and the environment it runs in. The
// exported methods are what an independent review needs (see Reviewer).
type Attempt struct {
	State
	reviewReceipt  map[string]any
	greenGoal      *verify.Pass
	goalPass       *verify.Pass
	goalLanded     bool
	reviewDecision string
	reviewEvidence any

	s                *sys.Session
	setupFailing     *verify.CommandResult
	blockerNote      string // invalid external blocker claim to prefix the next feedback
	deps             Deps
	observationEnv   []string // private Git object store during model-free preflight only
	freshCorrection  bool     // every correction verification runs all configured checks
	activeRebase     bool     // a moved active base must not restart builder work
	callerIndexMoved bool     // a caller commit through this checkout moved the index during a round
	roundIndex       string
	privateBadNames  map[string]bool
	reviewArchives   map[string]reviewArchive
	prefillsSeen     map[string]map[string]string
	repo             *git.Repo
	cache            *provider.Cache
	facts            *localFacts
	intent           *project.Intent
	model            *project.ModelSpec
	diag             *Diagnostic
	// ext is the external build executor of a fresh Build (nil: the native builder).
	ext *externalBuild
	// noEdit is the evidence for rounds that leave the candidate unchanged (noprogress.go).
	noEdit  noEditWatch
	unmoved unmovedWatch
	// design is the comparison the external builder's next round answers (design_comparison.go).
	design *designComparison
	// env is the previous builder pass's environment failures (envfailure.go).
	env envMemory
	// invalid is the review that just ended without a valid verdict (review_retry.go).
	invalid *invalidReview
	// reviewSeen is the seen tree of the running review session at its last request: the exact
	// candidate the reviewer owns at its last trusted review boundary (review_retry.go).
	reviewSeen string
	// force is the tool the request being sent must call (RequestSpec.ForceTool), so that the
	// size measured for it is that of the request actually sent.
	force string
	// baselineRunning is the baseline check in progress, and baselineStop the record of the one
	// a stop interrupted (baseline.go). Neither is persisted.
	baselineRunning *baselineRunning
	hostKeys        struct { // the Verification reuse keys of the last tree the host ledger asked about
		tree  string
		key   func(string) string
		cache map[string]func(string) string
	}
	baselineStop map[string]any
	// approved holds the approved bytes of every baseline file for the one restore of an
	// attempt (BaselineRestored); it is not persisted. Whether the restore was used is
	// State.RestoreUsed, which is.
	approved map[string]approvedFile
	// roundDone records the builder round in progress in the run record; the ending that
	// closes the record runs it first (runrecord.go).
	roundDone func()
	// The native builder's record rounds are its goal iterations: the number completed, the
	// feedback its current round received and when the round began.
	recRounds     int
	recFeedback   string
	recRoundStart time.Time
}

// noRunNotice follows a refusal that happened before any run was created (stdout, indented
// like the refusal's detail lines).
const noRunNotice = "no newly created Build run; correct the named prerequisite before trying again"

// Build is `kogen intent build <slug>` (chapters 03-07): the start checks, then the builder
// conversation with the fixers and a verification pass after each round; a green pass goes
// to independent review and a verified, still identical candidate is committed. A Build has
// no time or token limit: it ends with a commit, an integrity stop, a provider failure,
// context exhaustion, an invalid or unresolved review, or an interrupt.
//
// The returned exit code is the command's. A refusal before any run exists is the
// *sys.Error to show (its lines end with the notice that no run was created); an interrupt
// is *sys.Interrupted. Once a run exists every other end, landed or not, is reported by
// Build itself on stdout and returns err nil (an unexpected internal failure is the only
// other error; the exit code is then 70).
func Build(ctx context.Context, s *sys.Session, in Input) (exit int, err error) {
	var b *Attempt
	err = buildRun(ctx, s, in, &b)
	exit, resultErr := conclude(s, &b, err)
	recordOutcome(in.Outcome, b, err)
	return exit, resultErr
}

// Resume is `kogen intent resume <build-id>`: it continues a stopped Build of this checkout
// from its checkpoint as a new run, after every custody check, or reports that the Build
// already landed. Returns and errors are those of Build.
func Resume(ctx context.Context, s *sys.Session, in ResumeInput) (exit int, err error) {
	var b *Attempt
	err = resumeRun(ctx, s, in, &b)
	exit, resultErr := conclude(s, &b, err)
	recordOutcome(in.Outcome, b, err)
	return exit, resultErr
}

// recordOutcome captures only the attempt owned by this invocation, never a run directory lookup.
func recordOutcome(out *Outcome, b *Attempt, err error) {
	if out == nil {
		return
	}
	out.Checks = []verify.CommandResult{}
	out.PreFailingChecks = nil
	out.Error = nil
	errors.As(err, &out.Error)
	if b != nil && out.Error != nil {
		out.Error = b.stopError(b.setupStillFails(out.Error))
	}
	if b == nil {
		return
	}
	if b.LastPass != nil {
		out.Checks = append(out.Checks, b.LastPass.Checks...)
	}
	out.PreFailingChecks = b.preFailingChecks()
	out.Tree, _ = snapshotTree(b.repo, b.Start, b.Excluded)
}

// conclude turns the end of a command into its exit code, reporting a stopped or
// interrupted Build.
func conclude(s *sys.Session, pb **Attempt, err error) (int, error) {
	b := *pb
	var interrupted *sys.Interrupted
	var refusal *sys.Error
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &interrupted):
		if b != nil {
			if herr := b.interrupted(interrupted.Signal); herr != nil {
				return 70, herr
			}
		}
		return interrupted.ExitCode(), interrupted
	case errors.As(err, &refusal):
		if b == nil {
			refusal.Lines = append(refusal.Lines, noRunNotice)
			return refusal.Exit, refusal
		}
		exit, herr := b.stopped(b.setupStillFails(refusal))
		if herr != nil {
			return 70, herr
		}
		return exit, nil
	}
	return 70, err
}

func buildRun(ctx context.Context, s *sys.Session, in Input, out **Attempt) error {
	agent.ApplyBuildReview(in.Deps.Client)
	if in.Context != nil {
		if err := in.Context.Validate(); err != nil {
			return err
		}
	}
	repo, err := git.Open(in.Project, s.Env)
	if err != nil {
		return err
	}
	root := repo.Dir
	cfg, err := project.LoadConfig(root)
	if err != nil {
		return err
	}
	start := repo.Head()
	if start == "" {
		return sys.Fail("environment", "no_head", root+" has no commits; run kogen init", 3)
	}
	op, err := repo.OperationInProgress()
	if err != nil {
		return err
	}
	if op != "" {
		return sys.Fail("environment", "git_operation_in_progress", "a "+op+" is in progress; finish or abort it first", 3)
	}
	lock, err := git.AcquireBuild(root, s)
	if err != nil {
		return err
	}
	defer lock.Release()
	if repo.Head() != start {
		return sys.Fail("intent", "changed_since_approval", "HEAD changed while starting Build; review with kogen intent approve "+in.Slug, 1)
	}
	return checked(ctx, s, in, repo, cfg, start, out)
}

// cleanPaths is the Git rule of a Build (GIT-1): only this Intent's folder and acceptance
// files, and other Intents' own folders, may be uncommitted; other Intents stay out of the
// candidate and the commit (VER-10). It returns the folders to exclude.
func cleanPaths(repo *git.Repo, intent *project.Intent, approvedInputs []string, patchPath string) ([]string, error) {
	changed, err := repo.ChangedPaths()
	if err != nil {
		return nil, err
	}
	own := project.IntentDir(intent.Slug) + "/"
	var other, dirty []string
	for _, p := range changed {
		if strings.HasPrefix(p, ".kogen/intents/") && !strings.HasPrefix(p, own) {
			other = append(other, p)
		}
	}
	for _, p := range changed {
		if !slices.Contains(other, p) && !slices.Contains(intent.Acceptance, p) && !strings.HasPrefix(p, own) && !slices.Contains(approvedInputs, p) && (patchPath == "" || p != patchPath) {
			dirty = append(dirty, p)
		}
	}
	if len(dirty) > 0 {
		e := sys.Fail("environment", "dirty_tree",
			fmt.Sprintf("%d changed path(s) are not part of an Intent; commit, stash or discard them first", len(dirty)), 5)
		e.Lines = dirty[:min(20, len(dirty))]
		return nil, e
	}
	var excluded []string
	for _, p := range other {
		parts := strings.Split(p, "/")
		dir := strings.Join(parts[:min(3, len(parts))], "/")
		if !slices.Contains(excluded, dir) {
			excluded = append(excluded, dir)
		}
	}
	if patchPath != "" && !slices.Contains(excluded, patchPath) {
		excluded = append(excluded, patchPath)
	}
	return excluded, nil
}

// buildRoleNames are the configured model roles a Build signs in with, in order: the
// builder's then the review's.
var buildRoleNames = []string{"build", "review"}

// buildRoles are the provider roles a Build signs in with: the review's, and the builder's
// unless an external executor serves it (it uses its own sign-in, never a Kogen provider's).
func buildRoles(cfg *project.Config, names ...string) []provider.Role {
	if len(names) == 0 {
		names = buildRoleNames
	}
	var roles []provider.Role
	for _, name := range names {
		if role := cfg.Models[name]; !role.External() {
			roles = append(roles, providerRole(role))
		}
	}
	return roles
}

// checkLogins checks each pending native role's saved sign-in through the producer's
// credential path, in buildRoles order and without a model request: a fresh login needs no
// traffic, one near expiry is refreshed and saved, and the first failure stops the Build
// before its baseline. A login refusal keeps the producer's error and names the configured
// role; every other error passes through unchanged.
func checkLogins(ctx context.Context, s *sys.Session, c *provider.Client, cfg *project.Config, names []string) error {
	for _, name := range names {
		role := cfg.Models[name]
		if role.External() {
			continue
		}
		if err := c.CheckLogin(ctx, s, providerRole(role)); err != nil {
			if e, ok := sys.AsError(err); ok && e.Class == "provider" && e.Reason == "login" {
				e.Detail += " (" + name + " role)"
			}
			return err
		}
	}
	return nil
}

func checked(ctx context.Context, s *sys.Session, in Input, repo *git.Repo, cfg *project.Config, start string, out **Attempt) error {
	root, slug := repo.Dir, in.Slug
	if err := project.RequireIntentDir(root, slug); err != nil {
		return err
	}
	approval, err := project.ReadApproval(root, slug)
	if err != nil {
		return err
	}
	if approval == nil {
		return sys.Fail("intent", "not_approved", slug+" is not approved; review it with kogen intent approve "+slug, 5)
	}
	if approval.Base == "" || approval.Base != start {
		return sys.Fail("intent", "changed_since_approval", fmt.Sprintf("approval base: %s; current base: %s; review with kogen intent approve %s", approval.Base, start, slug), 1)
	}
	baseline, err := project.Baseline(root, slug, cfg)
	if err != nil {
		return err
	}
	if sha := project.Hash(root, baseline); sha != approval.SHA256 {
		return sys.Fail("intent", "changed_since_approval",
			fmt.Sprintf("%s changed after approval and is now %s; review it again with kogen intent approve %s", slug, short(sha), slug), 1)
	}
	source := project.SourceRefFromMap(approval.SourceProvenance)
	if err := project.ValidateSource(source); err != nil {
		return err
	}
	intent, err := project.LoadIntent(root, slug)
	if err != nil {
		return err
	}
	if err := missingAcceptance(root, slug, intent); err != nil {
		return err
	}
	allowed, err := project.ValidateProtectedEdits(root, slug, cfg, intent)
	if err != nil {
		return err
	}
	if !slices.Equal(allowed, approval.AllowedProtected) {
		return sys.Fail("intent", "changed_since_approval",
			slug+" declares protected edits that differ from the approved ones; review it again with kogen intent approve "+slug, 1)
	}
	proven, err := provenRequest(intent.Text)
	if err != nil {
		return err
	}
	provided, err := providedFiles(repo, slug)
	if err != nil {
		return err
	}
	shaped, err := shapedSpecFiles(repo, intent, approval)
	if err != nil {
		return err
	}
	approvedInputs := slices.Concat(provided, shaped)
	var patchPath string
	if proven != nil && providedPath(proven.Patch) {
		patchPath = proven.Patch
	}
	excluded, err := cleanPaths(repo, intent, approvedInputs, patchPath)
	if err != nil {
		return err
	}
	if !repo.CanCommit() {
		return sys.Fail("environment", "git_identity_missing", "no Git identity for the commit; run git config user.name \"<name>\" and git config user.email \"<email>\" (global or repository) before building", 3)
	}
	if intent.Model == nil {
		return sys.Fail("intent", "parse", "the Intent's Model: line cannot be read", 1)
	}
	stages, err := project.ParseStages(intent.Text)
	if err != nil {
		return sys.Fail("intent", "lint", err.Error(), 1)
	}
	plan := stageDefs(stages)
	var ext *externalBuild
	if proven == nil {
		if ext, err = selectExecutor(in.Deps, cfg.Models["build"]); err != nil {
			return err
		}
	}
	reviewer, err := selectReviewer(in.Deps, cfg.Models["review"])
	if err != nil {
		return err
	}
	if reviewer != nil {
		in.Deps.Reviewer = reviewer
	}
	roles := buildRoleNamesFor(proven)
	if err := provider.RequireLogin(s.Getenv("HOME"), buildRoles(cfg, roles...)); err != nil {
		return err
	}
	if err := checkLogins(ctx, s, in.Deps.Client, cfg, roles); err != nil {
		return err
	}
	if proven != nil {
		if err := checkProven(repo, start, proven); err != nil {
			return err
		}
	}
	if err := verify.RequireTools(s, in.Tools, root, cfg, false); err != nil {
		return err
	}
	if !intent.Model.None {
		if err := in.Tools.Require(); err != nil {
			return err
		}
	}
	run, err := StartRun(root)
	if err != nil {
		return err
	}
	facts, err := startFacts(root, slug, run, cfg, "", "")
	if err != nil {
		return err
	}
	if err := writePackageFacts(root, slug, cfg, intent); err != nil {
		return err
	}
	if in.Context != nil {
		if err := in.Context.capture(run); err != nil {
			return err
		}
	}
	// GIT-8: a Build that does not commit leaves the index as it found it.
	gitIndex, err := repo.IndexPath()
	if err != nil {
		return err
	}
	if err := repo.SaveIndex(filepath.Join(run.Dir, "index-at-start")); err != nil {
		return err
	}
	digests := map[string]string{}
	for _, p := range baseline {
		digests[p] = fileDigest(root, p)
	}
	// The per-machine lineup is protected throughout the Build without joining the
	// coordinator's baseline (which never lists it): its digest is recorded here, and
	// baselineDiff reports any change, creation or removal of it.
	digests[project.LocalModelsPath] = fileDigest(root, project.LocalModelsPath)
	startTree, err := snapshotTree(repo, start, excluded)
	if err != nil {
		return err
	}
	approvalFile, err := readBounded(project.ApprovalPath(root, slug))
	if err != nil {
		return err
	}
	b := &Attempt{
		State: State{
			Root: root, Slug: slug, Config: cfg, IntentText: intent.Text, Start: start, Baseline: baseline,
			BaselineDigests: digests, AllowedProtected: allowed, Excluded: core.NonNil(excluded), Run: run, GitIndex: gitIndex, StartTree: startTree,
			Phase: "startup", T0: time.Now().UnixMilli(), Continuation: Continuation{Stage: StageStartup},
			ApprovalBytes: encodeBase64(approvalFile), WorkingContext: map[string]*OwnerContext{},
			SourceProvenance: source, PromptCache: map[string]provider.CacheState{},
			Usage: core.ZeroTokens(), AttemptUsage: core.ZeroTokens(), CacheIDs: map[string]string{},
			StagePlan: plan, StageProgress: initialProgress(plan), Proven: proven,
		},
		s: s, deps: in.Deps, repo: repo, cache: provider.NewCache(nil), facts: facts, intent: intent, model: intent.Model, diag: in.Context, ext: ext,
	}
	b.protectProvided(approvedInputs)
	if err := b.openScreen(); err != nil {
		return err
	}
	b.captureApproved()
	*out = b
	b.openRecord("build", "", "", in.Deps.KogenVersion)
	run.Event(map[string]any{"event": "start", "slug": slug, "start_head": start, "approved": approval.SHA256})
	run.Event(agent.BudgetEvent(in.Deps.Client))
	if err := b.Save(b.Continuation); err != nil {
		return err
	}
	return b.begin(ctx)
}

// begin is a fresh Build's start checks (AUT-3..5) and then the builder.
func (b *Attempt) begin(ctx context.Context) error {
	if err := b.repo.CheckCommitMsg(b.s, b.intent.Title, b.Slug); err != nil {
		return err
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	if err := b.setupAtStart(ctx); err != nil {
		return err
	}
	if b.SetupRepair == "" {
		if err := verify.RequireTools(b.s, b.deps.Tools, b.Root, b.Config, true); err != nil {
			return err
		}
	}
	if err := b.BaselineIntact(); err != nil {
		return err
	}
	if b.SetupRepair == "" {
		if err := b.recordBaseline(ctx); err != nil {
			return err
		}
	}
	if b.Proven != nil {
		return b.landProven(ctx)
	}
	b.s.Puts("building " + b.Slug)
	if err := b.facts.update(b, "building", ""); err != nil {
		return err
	}
	b.Phase = "building"
	if err := b.Track(); err != nil {
		return err
	}
	brief, err := b.brief()
	if err != nil {
		return err
	}
	sess, err := b.startBuilder(ctx, brief)
	if err != nil {
		return err
	}
	return b.drive(ctx, sess, executor.Input{}, true)
}

func (b *Attempt) readiness() *verify.Readiness {
	return &verify.Readiness{Root: b.Root, Repo: b.repo, Config: b.Config, Tools: b.deps.Tools, Log: b.Run}
}

// ---- state, facts and checkpoints ----

// Track publishes the local facts of the Build's current state.
func (b *Attempt) Track() error { return b.facts.update(b, "", "") }

// Save makes c the continuation and publishes a complete checkpoint: the state together
// with the identity of the checkout, the candidate tree, the user's index and the
// approval, by atomic rename (0600).
func (b *Attempt) Save(c Continuation) error {
	_, err := b.save(c, "")
	return err
}

// save is Save, given the candidate tree when the caller knows the work tree is as it was when
// that tree was taken (nothing ran between the two saves); it returns the candidate it recorded.
func (b *Attempt) save(c Continuation, candidate string) (string, error) {
	b.Continuation = c
	b.PromptCache = b.cache.States()
	if err := b.Track(); err != nil {
		return "", err
	}
	if candidate == "" {
		var err error
		if candidate, err = snapshotTree(b.repo, b.Start, nil); err != nil {
			return "", err
		}
	}
	index, err := readBounded(b.GitIndex)
	if err != nil {
		return "", err
	}
	identity, err := fileIdentity(b.Root)
	if err != nil {
		return "", err
	}
	state, err := core.EncodeJSON(b.State)
	if err != nil {
		return "", err
	}
	if err := b.Run.TakeLogErr(); err != nil {
		return "", err
	}
	doc := Checkpoint{
		Version: 4, Identity: identity, Candidate: candidate, Index: encodeBase64(index),
		Approval: b.ApprovalBytes, State: state, StageProgress: b.StageProgress,
	}
	if b.Blocker != nil {
		if doc.RecoveryRaw, err = rawIdentity(b.repo, b.Root, b.StartTree); err != nil {
			return "", err
		}
	}
	return candidate, b.Run.PublishCheckpoint(doc)
}

// BaselineIntact is the baseline guard (VER-8): after every shell call, fixer and pass the
// baseline must be as approved, the same files (a new file in the Intent's folder or
// matching `protect` joins it) with the same bytes, except the allowed protected edits.
func (b *Attempt) BaselineIntact() error {
	if err := b.validateStages(); err != nil {
		return err
	}
	if err := b.validateWorkingContext(); err != nil {
		return err
	}
	if err := project.ValidateSource(b.SourceProvenance); err != nil {
		return err
	}
	aliased, err := b.aliasedAllowedPaths()
	if err != nil {
		return err
	}
	if len(aliased) > 0 {
		return baselineChangedError(aliased)
	}
	all, _, _, err := b.baselineDiff()
	if err != nil {
		return err
	}
	if len(all) > 0 {
		return baselineChangedError(all)
	}
	return nil
}

func baselineChangedError(changed []string) error {
	return sys.Fail("candidate", "baseline_changed", "the Build changed acceptance files: "+strings.Join(changed, ", ")+
		"; nothing was committed; review the files, then approve again or discard the edits", 1)
}

// baselineDiff is every path that differs from the approved baseline (changed files first, then
// added ones), with the changed and the added paths on their own. The per-machine lineup
// `.kogen/local/models.yaml` is guarded by its recorded digest alone: it never joins the
// coordinator's baseline, and a checkpoint without its digest (written before this guard) is
// not guarded by it.
func (b *Attempt) baselineDiff() (all, changed, added []string, err error) {
	now, err := project.Baseline(b.Root, b.Slug, b.Config)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, p := range b.Baseline {
		if !b.allowsEdit(p) && b.baselineFileChanged(b.Root, p) {
			changed = append(changed, p)
		}
	}
	if p := project.LocalModelsPath; !slices.Contains(b.Baseline, p) {
		if digest, ok := b.BaselineDigests[p]; ok && fileDigest(b.Root, p) != digest {
			changed = append(changed, p)
		}
	}
	for _, p := range now {
		if !slices.Contains(b.Baseline, p) && !b.allowsEdit(p) && !b.allowsScenarioArtifact(p) {
			added = append(added, p)
		}
	}
	return slices.Concat(changed, added), changed, added, nil
}

// approvedFile is a baseline file as approved: its bytes and mode, or that it was missing.
type approvedFile struct {
	data    []byte
	mode    os.FileMode
	missing bool
}

// captureApproved keeps the approved bytes of the baseline, for the one restore of an attempt.
// A file that does not match its approved digest is not kept (it cannot be restored).
func (b *Attempt) captureApproved() {
	b.approved = map[string]approvedFile{}
	for _, p := range b.Baseline {
		if fileDigest(b.Root, p) != b.BaselineDigests[p] {
			continue
		}
		path := filepath.Join(b.Root, p)
		info, err := os.Stat(path)
		if err != nil {
			b.approved[p] = approvedFile{missing: true}
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		b.approved[p] = approvedFile{data: data, mode: info.Mode().Perm()}
	}
}

// BaselineRestored is the baseline guard's call after a shell call. The first time in an
// attempt that the baseline differs from the approved one it puts every changed file back to
// its approved bytes, removes every added file and returns the message the Build is shown;
// the baseline is then as approved. Without a difference, on any later difference and when
// the approved bytes are unknown it does nothing (returns ""), and BaselineIntact then
// refuses as it always has.
func (b *Attempt) BaselineRestored() (string, error) {
	if b.RestoreUsed || b.approved == nil {
		return "", nil
	}
	_, changed, added, err := b.baselineDiff()
	if err != nil || len(changed)+len(added) == 0 {
		return "", err
	}
	for _, p := range changed {
		if _, ok := b.approved[p]; !ok {
			return "", nil
		}
	}
	b.RestoreUsed = true
	for _, p := range changed {
		if err := b.restoreFile(p, b.approved[p]); err != nil {
			return "", err
		}
	}
	for _, p := range added {
		if err := os.RemoveAll(filepath.Join(b.Root, p)); err != nil {
			return "", err
		}
	}
	if all, _, _, err := b.baselineDiff(); err != nil {
		return "", err
	} else if len(all) > 0 {
		return "", baselineChangedError(all)
	}
	var parts []string
	if len(changed) > 0 {
		parts = append(parts, "restored to the approved bytes: "+strings.Join(changed, ", "))
	}
	if len(added) > 0 {
		parts = append(parts, "removed (added files): "+strings.Join(added, ", "))
	}
	return "Note: acceptance files cannot be edited. The shell call changed them, so they were " + strings.Join(parts, "; ") +
		". Continue without editing acceptance files; a second edit in this attempt ends the Build.", nil
}

func (b *Attempt) restoreFile(p string, f approvedFile) error {
	path := filepath.Join(b.Root, p)
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	if f.missing {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, f.data, f.mode); err != nil {
		return err
	}
	return os.Chmod(path, f.mode)
}

func (b *Attempt) headIntact() error {
	head := b.repo.Head()
	if head == b.Start {
		return nil
	}
	current := "(missing)"
	if head != "" {
		current = short(head)
	}
	return sys.Fail("candidate", "head_moved",
		fmt.Sprintf("HEAD moved from %s to %s during the Build; nothing was committed", short(b.Start), current), 1)
}

// attempts is the provider's observer: each transport attempt goes to the run log.
type attempts struct{ run *Run }

func (a attempts) Attempt(record map[string]any) {
	a.run.Event(map[string]any{"event": "provider_attempt", "provider": record})
}

// Request sends one request of a conversation and returns the response and the input that
// was sent (reduced to a local working window when the request outgrew its budget). It
// validates custody first, checkpoints before and after, and keeps the Build's usage,
// model time and unknown-request count, the provider attempt records and the image
// delivery events (LOOP-10, GPT-9).
func (b *Attempt) Request(ctx context.Context, sp RequestSpec) (*provider.Response, []any, error) {
	if err := b.s.Err(); err != nil {
		return nil, nil, err
	}
	if err := b.validateStages(); err != nil {
		return nil, nil, err
	}
	if err := b.validateWorkingContext(); err != nil {
		return nil, nil, err
	}
	if err := project.ValidateSource(b.SourceProvenance); err != nil {
		return nil, nil, err
	}
	b.force = sp.ForceTool
	defer func() { b.force = "" }()
	input, err := b.prepareContext(sp.Owner, sp.Role, sp.Instructions, sp.Input, sp.Tools)
	if err != nil {
		return nil, nil, err
	}
	if sp.Prefill != nil {
		if input, err = sp.Prefill(input); err != nil {
			return nil, nil, err
		}
	}
	cont := b.Continuation
	switch {
	case sp.Retain != nil:
		sp.Retain(&cont, input)
	case sp.Owner == "build":
		cont.Input = input
	}
	// The work tree is not touched until the response arrives: the saves around the request
	// record the candidate taken by the first.
	candidate, err := b.save(cont, "")
	if err != nil {
		return nil, nil, err
	}
	if sp.Owner == "build" && b.recRounds > 0 && b.recFeedback == "" {
		b.recFeedback = recordedUserText(sp.Input)
	}
	t0 := time.Now()
	b.s.Progress(fmt.Sprintf("kogen: %s request %s/%s", sp.Owner, sp.Role.Model, sp.Role.Effort))
	b.UnknownRequests++
	if _, err := b.save(b.Continuation, candidate); err != nil {
		return nil, nil, err
	}
	var parent any
	if b.RootRun != nil {
		parent = *b.RootRun
	}
	req := provider.Request{
		Role: providerRole(sp.Role), Instructions: sp.Instructions, Input: input, Tools: sp.Tools, ToolChoice: sp.ForceTool, CacheID: b.cacheID(sp.Owner), Cache: b.cache,
		Context: map[string]any{
			"phase": sp.Owner, "role": sp.Owner, "run_id": b.Run.ID, "slug": b.Slug, "lineage": parent,
			"pass": b.Pass, "repair": b.Repairs,
		},
	}
	requestBytes := b.requestBytes(req)
	resp, err := tools.Deliver(input, sp.Owner, b.Run.Event, func() (*provider.Response, error) {
		resp, err := b.deps.Client.Respond(ctx, b.s, req, attempts{b.Run})
		return resp, agent.NameBudgetExpiry(err, b.deps.Client.ResponseBudget)
	})
	if err != nil {
		return nil, nil, err
	}
	wall := time.Since(t0).Milliseconds()
	b.UnknownRequests--
	b.ModelActiveMS += wall
	got := responseTokens(sp.Role, resp)
	b.AttemptUsage = b.AttemptUsage.Plus(got)
	b.Usage = b.Usage.Plus(got)
	if _, err := b.save(Continuation{Stage: StageTool, Owner: sp.Owner, Response: resp.Items, Request: true}, candidate); err != nil {
		return nil, nil, err
	}
	b.s.Progress(fmt.Sprintf("kogen: %s response %s wall_ms=%d", sp.Owner, got.Line(), wall))
	event := map[string]any{
		"event": "request", "operation_id": resp.OperationID, "role": sp.Owner, "model": sp.Role.Model,
		"effort": sp.Role.Effort, "usage": requestUsageOf(got, resp), "wall_ms": wall, "request_bytes": requestBytes,
	}
	if sp.Owner == "build" {
		event["items"] = b.Run.retainItems(input)
		responseItems := make([]any, len(resp.Items))
		for i, item := range resp.Items {
			responseItems[i] = item
		}
		event["response_items"] = b.Run.retainItems(responseItems)
		event["response_id"] = resp.ID
		if b.Run.LogErr() != nil {
			return nil, nil, b.Save(b.Continuation)
		}
	}
	if sp.Owner == "review" {
		event["review_round"] = b.Review
	} else {
		event["build_round"] = b.Round
	}
	b.Run.Event(event)
	return resp, input, nil
}

// Verify runs one verification pass over the current candidate (VER-1..10): numbered from 1
// in this Build, recorded in the run log and as b.LastPass. The fixers belong to the end of a
// builder round, not to a pass.
func (b *Attempt) Verify(ctx context.Context) (verify.Pass, error) {
	if err := b.promoteModel(); err != nil {
		return verify.Pass{}, err
	}
	tree, err := snapshotTree(b.repo, b.Start, b.Excluded)
	if err != nil {
		return verify.Pass{}, err
	}
	if err := b.historyIntact(tree); err != nil {
		return verify.Pass{}, err
	}
	if err := b.provenUnchanged(tree); err != nil {
		return verify.Pass{}, err
	}
	if green := b.greenGoal; green != nil {
		b.greenGoal = nil
		if green.Tree == tree {
			return *green, nil
		}
	}
	if red, err := b.affectedRed(ctx); err != nil {
		return verify.Pass{}, err
	} else if red != nil {
		b.LastPass = red
		return *red, b.Track()
	}
	models, err := maintainedModels(b.Root)
	if err != nil {
		return verify.Pass{}, err
	}
	b.Pass++
	if err := b.Track(); err != nil {
		return verify.Pass{}, err
	}
	if err := b.facts.update(b, "verifying", ""); err != nil {
		return verify.Pass{}, err
	}
	if failed, err := b.cleanSetupPass(ctx, b.Pass); err != nil {
		return verify.Pass{}, err
	} else if failed != nil {
		b.LastPass = failed
		return *failed, b.Track()
	}
	in := b.verifyInput(b.Pass)
	in.MaintainedModels = models
	var pass verify.Pass
	noScenario := false
	unobservable := b.noScenarioReason() != ""
	if count, scErr := scenarioCount(b.Root, b.Slug); scErr != nil || count == 0 {
		noScenario = true
	}
	switch {
	case noScenario:
		pass, err = b.verifyPureRemoval(ctx, in)
	case b.allowsEdit(project.ConfigPath):
		pass, err = b.verifyProgress(ctx, in)
	default:
		pass, err = b.verifyReusing(ctx, in)
	}
	if err != nil {
		return verify.Pass{}, err
	}
	if noScenario && !unobservable {
		b.checkNoScenario(&pass)
	}
	if pass.Tree != "" {
		if err := b.historyIntact(pass.Tree); err != nil {
			return verify.Pass{}, err
		}
	}
	b.setupOutcome(pass)
	if !slices.ContainsFunc(pass.Setup, commandFailed) {
		if err := b.replay(ctx, &pass); err != nil {
			return verify.Pass{}, err
		}
		if err := b.runProofs(ctx, &pass); err != nil {
			return verify.Pass{}, err
		}
		if !unobservable {
			if err := b.checkBuilderModel(ctx, &pass); err != nil {
				return verify.Pass{}, err
			}
		}
		if !noScenario {
			if err := b.checkBaseScenarios(ctx, &pass); err != nil {
				return verify.Pass{}, err
			}
		}
		if err := b.checkLandingSpec(ctx, &pass); err != nil {
			return verify.Pass{}, err
		}
	}
	if err := b.checkAddedSilencing(&pass); err != nil {
		return verify.Pass{}, err
	}
	if err := b.checkAddedComments(&pass); err != nil {
		return verify.Pass{}, err
	}
	if err := b.checkAddedPrivateInfo(&pass); err != nil {
		return verify.Pass{}, err
	}
	b.LastPass = &pass
	if err := b.provenHeld(pass); err != nil {
		return verify.Pass{}, err
	}
	return pass, b.Track()
}

func (b *Attempt) verifyInput(n int) verify.Input {
	return verify.Input{
		Root: b.Root, Repo: b.repo, Config: b.Config, Intent: b.intent, Start: b.Start, Excluded: b.Excluded,
		N: n, RunDir: b.Run.Dir, Tools: b.deps.Tools, Log: b.Run, Intact: b.BaselineIntact,
		Dependencies:     b.preFailingLast(),
		Scenarioless:     false,
		AllowedProtected: b.AllowedProtected,
	}
}

func writePackageFacts(root, slug string, cfg *project.Config, intent *project.Intent) error {
	if err := project.WritePackageFacts(root, slug, cfg); err != nil {
		return err
	}
	if intent == nil || len(intent.Acceptance) != 0 || !featureAbsent(root, slug) || !review.IsRequestIntent(intent.Text) {
		return nil
	}
	path := filepath.Join(root, ".kogen/local/packages", slug+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	doc["package_state"] = "valid"
	return atomicJSON(path, doc)
}

// PassFeedback is what goes back to the repair owner after a red pass; completion names the
// tool the owner calls when done ("finish", "submit_review").
func (b *Attempt) PassFeedback(pass verify.Pass, completion string) string {
	acceptance := ""
	if cfg := b.verificationConfig(); cfg.Acceptance != nil {
		acceptance = cfg.Acceptance.Run
	}
	pass, _ = b.deferPreFailing(pass)
	return pass.Feedback(acceptance, completion)
}

func (b *Attempt) elapsed() time.Duration { return time.Since(time.UnixMilli(b.T0)) }

// phaseProgress retains the phase's message and measures from the original Build start.
func (b *Attempt) phaseProgress(line string) string {
	return fmt.Sprintf("%s (%d s)", line, b.elapsed()/time.Second)
}

// Verification owns its progress messages and writes them through the session. Adapt
// only its boundary lines, leaving command notices and diagnostics untouched.
type verifyProgressWriter struct {
	io.Writer
	b *Attempt
}

func (w verifyProgressWriter) Write(p []byte) (int, error) {
	line := string(p)
	if strings.HasPrefix(line, "kogen: verifying (pass ") || strings.HasPrefix(line, "kogen: pass ") {
		_, err := io.WriteString(w.Writer, w.b.phaseProgress(strings.TrimSuffix(line, "\n"))+"\n")
		if err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return w.Writer.Write(p)
}

func (b *Attempt) verifyProgress(ctx context.Context, in verify.Input) (verify.Pass, error) {
	stderr := b.s.Stderr
	b.s.Stderr = verifyProgressWriter{Writer: stderr, b: b}
	defer func() { b.s.Stderr = stderr }()
	return verify.Verify(ctx, b.s, in)
}
