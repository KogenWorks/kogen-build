package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/agent"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
)

var buildID = regexp.MustCompile(`^[a-f0-9]{8}$`)

// notBuildIDDetail is the refusal of an argument that is not shaped like a Build id.
func notBuildIDDetail(arg string) string {
	return strconv.Quote(arg) + " is not a Build id; a Build id is 8 lowercase hexadecimal characters, such as 0a1b2c3d; kogen intent list lists Build attempts"
}

// noRecordedBuildDetail is the refusal of a well-formed id whose run directory does not exist.
func noRecordedBuildDetail(id string) string {
	return "Build " + id + ": no Build with this id in this checkout; kogen intent list lists Build attempts"
}

func refuse(id, reason, kind string) *sys.Error {
	if kind == "" {
		kind = "resume_refused"
	}
	return sys.Fail("candidate", kind, "Build "+id+": "+reason+
		"; inspect the checkpoint and checkout, correct drift or obtain fresh approval for a new Build", 1)
}

func resumeRun(ctx context.Context, s *sys.Session, in ResumeInput, out **Attempt) error {
	agent.ApplyBuildReview(in.Deps.Client)
	repo, err := git.Open(in.Project, s.Env)
	if err != nil {
		return err
	}
	lock, err := git.AcquireBuild(repo.Dir, s)
	if err != nil {
		return err
	}
	defer lock.Release()
	return resumeLocked(ctx, s, in, repo, out)
}

// decodeCheckpoint reads a checkpoint file: a version 4 state. why is the reason a resume is
// refused.
func decodeCheckpoint(raw []byte) (loaded *Loaded, why string) {
	const malformed = "malformed required checkpoint fields"
	v, err := decodeJSONNumbers(raw)
	m, ok := v.(map[string]any)
	if err != nil || !ok {
		return nil, malformed
	}
	version, ok := m["version"]
	if !ok {
		return nil, malformed
	}
	n, _ := version.(json.Number)
	switch n {
	case "4":
		var doc Checkpoint
		dec := json.NewDecoder(bytes.NewReader(raw))
		if err := dec.Decode(&doc); err != nil || len(doc.State) == 0 {
			return nil, malformed
		}
		st, ok := decodeState(doc.State)
		if !ok {
			return nil, malformed
		}
		loaded = &Loaded{Doc: doc, State: st}
	default:
		return nil, "incompatible checkpoint version " + inspectScalar(version)
	}
	if !validCheckpointState(loaded.State, &loaded.Doc) {
		return nil, malformed
	}
	for _, field := range []string{loaded.Doc.Index, loaded.Doc.Approval} {
		if _, err := decodeBase64(field); err != nil {
			return nil, malformed
		}
	}
	return loaded, ""
}

func inspectScalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case string:
		return core.InspectString(x)
	case json.Number:
		return x.String()
	case bool:
		return fmt.Sprint(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// reviewBlocked is whether the checkpoint is a blocked independent review: the terminal blocking
// verdict at review_verify, or its explicit reopening that stopped before its decision. Such a
// review is resumed against the checkout as it is, so an external repair of the candidate is not
// drift: the resume verifies it fresh and returns the finding to the same reviewer.
func (b *Attempt) reviewBlocked() bool {
	switch c := b.Continuation; c.Stage {
	case StageReviewRetry:
		return true
	case StageReviewVerify:
		sess, err := review.DecodeSession(c.Review)
		return err == nil && sess.Verdict != nil && sess.Verdict.Verdict == "changes"
	}
	return false
}

// resumePreflight is the single native refusal path, before any run or checkout write.
func resumePreflight(ctx context.Context, s *sys.Session, in ResumeInput, repo *git.Repo, evidence *resumeEvidence) error {
	root, id := repo.Dir, in.ID
	if !buildID.MatchString(id) {
		return sys.Fail("candidate", "resume_unsupported", notBuildIDDetail(id), 1)
	}
	path := filepath.Join(root, ".kogen/local/runs", id, "checkpoint.json")
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		return sys.Fail("candidate", "resume_unsupported", noRecordedBuildDetail(id), 1)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return refuse(id, "unknown checkpoint: absent checkpoint", "resume_unsupported")
	}
	evidence.raw = raw
	loaded, why := decodeCheckpoint(raw)
	if why != "" {
		return refuse(id, "unknown checkpoint: "+why, "")
	}
	doc := loaded.Doc
	evidence.doc = doc
	b := &Attempt{State: *loaded.State, s: s, deps: in.Deps, repo: repo, cache: provider.NewCache(loaded.State.PromptCache)}
	b.observationEnv = evidence.gitEnv
	evidence.b = b
	if err := b.validateWorkingContext(); err != nil {
		return err
	}
	if err := project.ValidateSource(b.SourceProvenance); err != nil {
		return err
	}
	identity, err := fileIdentity(root)
	if err != nil {
		return err
	}
	if b.Root != root || doc.Identity != identity {
		return refuse(id, "another checkout identity", "")
	}
	gitIndex, err := repo.IndexPath()
	if err != nil {
		return err
	}
	runDir := filepath.Dir(path)
	if b.Run.ID != id || b.Run.Dir != runDir || b.Run.LogPath != filepath.Join(runDir, "log.jsonl") || b.GitIndex != gitIndex {
		return refuse(id, "checkpoint run/index paths changed", "")
	}
	if evidence.correction {
		if outcome := runOutcome(root, id); outcome != "no_progress" {
			why := "the Build's recorded outcome is " + outcome
			if outcome == "" {
				why = "the Build has no recorded outcome"
			}
			return refuse(id, why+"; the corrected-candidate continuation only accepts a Build that stopped as no_progress", "")
		}
	}
	head := repo.Head()
	if c := b.Continuation; c.Stage == StageLanded && head == c.Commit {
		parent, err1 := repo.Resolve(c.Commit + "^")
		if c.AlreadyPresent && c.Commit == b.Start {
			parent, err1 = b.Start, nil
		}
		tree, err2 := repo.Resolve(c.Commit + "^{tree}")
		commitTree, err3 := treeWithoutIntentDirEnv(repo, b.LastPass.Tree, b.Slug, evidence.gitEnv)
		if err1 != nil || err2 != nil || err3 != nil || parent != b.Start || tree != commitTree ||
			b.LastReview.Tree != b.LastPass.Tree || !b.LastPass.Green {
			return refuse(id, "already-landed commit provenance changed", "")
		}
		evidence.landed = true
		if c.AlreadyPresent {
			s.Puts("Build " + id + " already present at HEAD " + c.Commit)
		} else {
			s.Puts("Build " + id + " already landed " + c.Commit)
		}
		return nil
	}
	if head != b.Start {
		// A definite commit_failed checkpoint whose reviewed delta replays cleanly onto the
		// observed destination continues on that new base (the moved-base route) instead of
		// refusing. Every other moved or uncertain HEAD stays refused.
		if b.Continuation.Stage == StageCommitFailed && b.Proven == nil && !evidence.correction && evidence.movedBaseRoute {
			if destTree, err := repo.Resolve(head + "^{tree}"); err == nil && destTree != doc.Candidate && destTree != b.Continuation.Tree {
				if rebased, ok := cleanReplayTree(repo, evidence.gitEnv, b.Start, head, doc.Candidate); ok {
					if branch, err := repo.OK("rev-parse", "--symbolic-full-name", "HEAD"); err == nil && strings.HasPrefix(strings.TrimSpace(branch), "refs/heads/") {
						evidence.movedBase, evidence.dest, evidence.rebased, evidence.branch = true, head, rebased, strings.TrimSpace(branch)
					}
				}
			}
		}
		if evidence.movedBase {
			if err := b.checkMovedReplay(doc.Candidate, evidence.rebased); err != nil {
				return refuse(id, err.Error(), "")
			}
		}
		if !evidence.movedBase {
			e := refuse(id, "HEAD moved or uncertain commit; inspect git log", "")
			// A Build stopped inside its commit step may have created HEAD before kogen ended
			// (CLI-8): name that commit instead of leaving the user to find it.
			if parent, err := repo.Resolve(head + "^"); err == nil && parent == b.Start && b.Continuation.Stage == StageCommit && len(head) >= 8 {
				e.Lines = append(e.Lines, "HEAD is "+head+", created after this Build's last checkpoint; inspect it with git show "+head[:8])
			}
			return e
		}
	}
	if slices.Contains([]string{StageTool, StageCommit, StageStartup}, b.Continuation.Stage) {
		return refuse(id, "uncertain "+b.Continuation.Stage+" boundary; inspect effects before starting a freshly approved Build", "")
	}
	if b.Proven != nil && b.reviewBlocked() {
		return refuse(id, "Review blocked a proven commit, which cannot be repaired; prove a new commit and approve again", "")
	}
	if b.Blocker != nil {
		return refuse(id, "protected-contract blocker requires correction and fresh approval", "")
	}
	// An external executor's Build has resume capability none: refuse before any new run,
	// facts or checkpoint exists, like every other refusal here. Only the builder's own
	// unfinished session is the work that cannot continue; at a review stage the builder has
	// finished and the Build resumes as a native one does.
	if why := b.builderResumeRefusal(); why != "" {
		return refuse(id, why, "")
	}
	approval, err := readBounded(project.ApprovalPath(root, b.Slug))
	if err != nil {
		return refuse(id, "approval: "+err.Error(), "")
	}
	saved, derr := decodeBase64(doc.Approval)
	if derr != nil || !bytes.Equal(approval, saved) {
		return refuse(id, "approval changed", "")
	}
	marked, err := project.ReadApproval(root, b.Slug)
	if err != nil || marked == nil {
		return refuse(id, "approval cannot be read", "")
	}
	if !slices.Equal(b.AllowedProtected, marked.AllowedProtected) {
		return refuse(id, "approved protected edits changed", "")
	}
	if len(b.AllowedProtected) > 0 {
		if err := b.BaselineIntact(); err != nil {
			return refuse(id, err.Error(), "")
		}
	} else {
		for _, p := range b.Baseline {
			if b.baselineFileChanged(root, p) {
				return refuse(id, "baseline changed: "+p, "")
			}
		}
		cfg, err := project.LoadConfig(root)
		if err != nil {
			return err
		}
		baseline, err := project.Baseline(root, b.Slug, b.Config)
		if err != nil {
			return err
		}
		if !sameConfig(cfg, b.Config) || !slices.Equal(b.baselineWithoutScenarioArtifacts(baseline), b.projectBaseline()) {
			return refuse(id, "baseline/configuration changed", "")
		}
	}
	b.captureApproved()
	// An external review role is served by its own executor on resume too, never natively.
	if reviewer, err := selectReviewer(in.Deps, b.Config.Models["review"]); err != nil {
		return err
	} else if reviewer != nil {
		b.deps.Reviewer = reviewer
	}
	if intent, err := project.ReadIntent(root, b.Slug, nil); err != nil || intent.Text != b.IntentText {
		return refuse(id, "saved Intent differs from exact approved contract", "")
	}
	// The user's index must record exactly what it recorded at the checkpoint. A plain `git
	// status` may since have refreshed its stat cache: that alone is not a change.
	savedIndex, _ := decodeBase64(doc.Index)
	currentIndex, err := readBounded(b.GitIndex)
	if err != nil {
		return refuse(id, err.Error(), "")
	}
	refreshed := !bytes.Equal(currentIndex, savedIndex)
	if refreshed {
		format, err := repo.ObjectFormat()
		if err != nil || !git.StagedEquivalent(currentIndex, savedIndex, format) {
			return refuse(id, "index/staged custody changed", "")
		}
	}
	original := filepath.Join(b.Run.Dir, "index-at-start")
	if backup, err := readBounded(original); err != nil || !bytes.Equal(backup, savedIndex) {
		return refuse(id, "original index backup missing or damaged: "+original, "")
	}
	candidate, err := snapshotTreeEnv(repo, b.Start, nil, evidence.gitEnv)
	if err != nil {
		return err
	}
	if evidence.correction {
		evidence.candidate = candidate
		paths, err := b.observedChanges(doc.Candidate, candidate)
		if err != nil {
			return err
		}
		evidence.changed = paths
		// Unrelated work is refused: any path under .kogen/ outside the ignored .kogen/local/
		// state. Protected-baseline paths are already refused by the baseline digest check above.
		for _, p := range paths {
			if strings.HasPrefix(p, ".kogen/") && !strings.HasPrefix(p, ".kogen/local/") {
				return refuse(id, "unrelated path changed: "+p, "")
			}
		}
	} else if candidate != doc.Candidate && !b.reviewBlocked() {
		paths, err := b.observedChanges(doc.Candidate, candidate)
		if err != nil {
			return err
		}
		detail := "candidate contents/modes or unrelated paths changed: " + strings.Join(paths, ", ")
		if c := b.Continuation; c.Stage == StageReviewOnly {
			tree, err := snapshotTreeEnv(repo, b.Start, b.Excluded, evidence.gitEnv)
			if err != nil {
				detail += "; the candidate review tree cannot be inspected: " + err.Error()
			} else if tree != c.Pass.Tree {
				detail += "; " + b.treeDrift(tree, c.Pass.Tree)
			}
		}
		return refuse(id, detail, "")
	}

	if evidence.movedBase {
		reviewed, err := snapshotTreeEnv(repo, b.Start, b.Excluded, evidence.gitEnv)
		if err != nil || reviewed != b.Continuation.Tree {
			return refuse(id, "saved candidate is not the reviewed tree", "")
		}
	}

	b.intent, err = stateIntent(&b.State)
	if err != nil {
		return err
	}
	b.model = b.intent.Model
	// A review-only checkpoint starts a fresh review of its saved green pass: before any new
	// run, that pass must be complete green evidence of the tree its retry record concerns. The
	// checkout is the checkpoint's candidate, which differs from that tree only by the stopped
	// reviewer's edits.
	if b.Continuation.Stage == StageReviewOnly {
		why, err := b.reviewOnlyRefusal()
		if err != nil {
			return err
		}
		if why != "" {
			return refuse(id, why, "")
		}
	}
	if b.Continuation.Stage == StageUsageLimit {
		b.ext, err = selectExecutor(in.Deps, b.Config.Models["build"])
		if err != nil {
			return err
		}
		if b.ext == nil || b.Executor == nil || b.ext.desc.Name != b.Executor.Name {
			return refuse(id, "usage-limit executor changed", "")
		}
	}
	// An external review cannot be continued: before any new run, say whether a fresh review
	// of its recorded green base can start.
	if why := b.externalReviewRefusal(); why != "" {
		return refuse(id, why, "")
	}
	evidence.currentIndex, evidence.refreshed = currentIndex, refreshed
	evidence.forgiven = hasForgivenPass(doc.State, b)
	return nil
}

func hasForgivenPass(raw json.RawMessage, b *Attempt) bool {
	var legacy struct {
		UnreliableChecks []struct {
			Pass int `json:"pass"`
		} `json:"unreliable_checks"`
	}
	if json.Unmarshal(raw, &legacy) != nil || len(legacy.UnreliableChecks) == 0 {
		return false
	}
	for _, u := range legacy.UnreliableChecks {
		if b.LastPass != nil && b.LastPass.N == u.Pass {
			return true
		}
		if b.Continuation.Pass != nil && b.Continuation.Pass.N == u.Pass {
			return true
		}
		if b.Continuation.Base != nil && b.Continuation.Base.N == u.Pass {
			return true
		}
	}
	return false
}

type resumeEvidence struct {
	gitEnv            []string
	b                 *Attempt
	doc               Checkpoint
	raw, currentIndex []byte
	refreshed, landed bool
	forgiven          bool
	// correction marks the corrected-candidate continuation: the saved-candidate-tree equality
	// check is replaced by the no_progress outcome gate and the unrelated-path gate, and the
	// observed candidate tree and changed paths are kept for the CorrectionPlan.
	correction bool
	candidate  string
	changed    []string
	// movedBaseRoute marks the plain resume entry point, the only caller that may take the
	// moved-destination continuation; the fleet adapter and correction keep their own behavior.
	movedBaseRoute bool
	// movedBase marks the moved-destination continuation of a definite commit_failed
	// checkpoint: the reviewed delta replays cleanly onto the observed destination commit.
	movedBase bool
	dest      string
	rebased   string
	branch    string
}

func resumeLocked(ctx context.Context, s *sys.Session, in ResumeInput, repo *git.Repo, out **Attempt) error {
	var evidence resumeEvidence
	evidence.movedBaseRoute = true
	view, cleanup, err := privateResumeRepo(repo)
	if err != nil {
		return err
	}
	defer cleanup()
	evidence.gitEnv = view
	if err := resumePreflight(ctx, s, in, repo.Observing(), &evidence); err != nil {
		return err
	}
	return continueResume(ctx, s, in, repo, evidence, out)
}

func continueResume(ctx context.Context, s *sys.Session, in ResumeInput, repo *git.Repo, evidence resumeEvidence, out **Attempt) error {
	if evidence.landed {
		return nil
	}
	if err := startResumedRun(s, in, repo, evidence, out); err != nil {
		return err
	}
	if evidence.movedBase {
		return evidence.b.resumeMovedBase(ctx, evidence)
	}
	if evidence.forgiven {
		b := evidence.b
		switch b.Continuation.Stage {
		case StageCommitFailed, StageReview, StageReviewVerify, StageReviewRetry, StageReviewOnly:
			pass, err := b.Verify(ctx)
			if err != nil {
				return err
			}
			if !pass.Green {
				return sys.Fail("verification", "check_failed",
					"saved pass rested on a forgiven failure; checks failed on resume: "+strings.Join(pass.Failing, ", "), 1)
			}
			if b.Continuation.Pass != nil {
				b.Continuation.Pass = &pass
			}
			if b.Continuation.Base != nil {
				b.Continuation.Base = &pass
			}
		default:
			if b.LastPass != nil {
				b.LastPass.Green = false
			}
		}
	}
	return evidence.b.resumeStage(ctx)
}

// startResumedRun starts the one new run bound to the original Build: the parent/root link, the
// inherited facts, the custody copy of the user's index and the initial checkpoint. It is shared
// by plain Resume and the corrected-candidate continuation; the caller then drives its own stage.
func startResumedRun(s *sys.Session, in ResumeInput, repo *git.Repo, evidence resumeEvidence, out **Attempt) error {
	b := evidence.b
	b.repo = repo
	b.observationEnv = nil
	root, id := repo.Dir, in.ID
	currentIndex, refreshed := evidence.currentIndex, evidence.refreshed
	savedIndex, _ := decodeBase64(evidence.doc.Index)
	root0 := id
	if b.RootRun != nil {
		root0 = *b.RootRun
	}
	run, err := StartRun(root)
	if err != nil {
		return err
	}
	facts, err := startFacts(root, b.Slug, run, b.Config, id, root0)
	if err != nil {
		return err
	}
	// The custody copy is the user's index as it is now, equivalent to the saved one.
	if err := os.WriteFile(filepath.Join(run.Dir, "index-at-start"), currentIndex, 0o666); err != nil {
		return err
	}
	b.facts = facts
	facts.inherit(b, b.Run)
	b.Run, b.Parent, b.RootRun = run, &id, &root0
	b.AttemptUsage = core.ZeroTokens()
	*out = b
	b.openRecord("resume", id, root0, in.Deps.KogenVersion)
	run.rec.parkedWait(root, id)
	s.Puts(fmt.Sprintf("resuming Build %s as %s (root %s)", id, run.ID, root0))
	event := map[string]any{"event": "resume", "parent": id, "root": root0}
	if refreshed {
		s.Progress("kogen: the index stat cache was refreshed since Build " + id + "; staged entries are unchanged")
		event["index"] = "stat_refreshed"
		event["checkpoint_index_sha256"], event["index_sha256"] = core.HashHex(savedIndex), core.HashHex(currentIndex)
	}
	run.Event(event)
	run.Event(agent.BudgetEvent(in.Deps.Client))
	return b.Save(b.Continuation)
}
