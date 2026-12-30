package build

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

type UnreliableCheck struct {
	Name            string `json:"name"`
	Command         string `json:"command"`
	Pass            int    `json:"pass"`
	CandidateStatus int    `json:"candidate_status"`
	CandidateRerun  int    `json:"candidate_rerun_status"`
	BaseStatus      int    `json:"base_status"`
	BaseSetupFailed bool   `json:"base_setup_failed,omitempty"`
	BaseSetupError  string `json:"base_setup_error,omitempty"`
	CandidateOutput string `json:"candidate_output,omitempty"`
	BaseOutput      string `json:"base_output,omitempty"`
}

func (b *Attempt) checkUnreliable(ctx context.Context, pass *verify.Pass) error {
	if b.activeRebase || b.freshCorrection || b.inReviewVerify || pass == nil || !pass.Clean || len(pass.Moved) != 0 || slices.ContainsFunc(pass.Setup, commandFailed) {
		return nil
	}
	configured := make(map[string]project.Check, len(b.Config.Checks))
	for _, c := range b.Config.Checks {
		configured[c.Name] = c
	}
	baselineFailed := map[string]bool{}
	for _, r := range b.baselineFailures() {
		baselineFailed[r.Name] = true
	}
	resolvedAny := false
	for i := range pass.Checks {
		r := pass.Checks[i]
		if r.Status == 0 || isSyntheticCheck(r.Name) || baselineFailed[r.Name] {
			continue
		}
		if _, ok := configured[r.Name]; !ok {
			continue
		}
		resolved, updated, err := b.evaluateUnreliable(ctx, pass.N, r)
		if err != nil {
			return err
		}
		if resolved {
			pass.Checks[i] = updated
			pass.Failing = slices.DeleteFunc(slices.Clone(pass.Failing), func(n string) bool { return n == r.Name })
			resolvedAny = true
		}
	}
	if !resolvedAny || len(pass.Failing) > 0 {
		return nil
	}
	if len(pass.NotRun) > 0 {
		for _, c := range b.Config.Checks {
			if !slices.Contains(pass.NotRun, c.Name) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			res, err := b.runCheckCommand(c.Run, b.Root)
			if err != nil {
				return err
			}
			cmdRes := verify.CommandResult{Name: c.Name, Command: c.Run, Status: res.Status, Output: verify.Cap(res.Output)}
			pass.NotRun = slices.DeleteFunc(slices.Clone(pass.NotRun), func(n string) bool { return n == c.Name })
			if cmdRes.Status != 0 && !baselineFailed[c.Name] {
				resolved, updated, err := b.evaluateUnreliable(ctx, pass.N, cmdRes)
				if err != nil {
					return err
				}
				if resolved {
					cmdRes = updated
				} else {
					pass.Failing = append(pass.Failing, c.Name)
				}
			} else if cmdRes.Status != 0 {
				pass.Failing = append(pass.Failing, c.Name)
			}
			pass.Checks = append(pass.Checks, cmdRes)
		}
	}
	if len(pass.Failing) == 0 && len(pass.NotRun) == 0 &&
		!slices.ContainsFunc(slices.Concat(pass.Setup, pass.Checks), commandFailed) &&
		(pass.Acceptance == nil || len(pass.Acceptance.Problems) == 0) &&
		!pass.Model.Failed() {
		pass.Green = true
	}
	return nil
}

func (b *Attempt) evaluateUnreliable(ctx context.Context, passN int, failed verify.CommandResult) (bool, verify.CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return false, failed, err
	}
	candRerun, err := b.runCheckCommand(failed.Command, b.Root)
	if err != nil {
		return false, failed, err
	}
	baseRes, baseSetupErr, err := b.runCheckOnBase(ctx, failed.Command)
	if err != nil {
		return false, failed, err
	}
	scope := intentScopeText(b.IntentText)
	inScope := textNames(scope, failed.Name) || b.intentNamesFileOf(failed.Command+"\n"+failed.Output)
	unreliable := candRerun.Status == 0 || (baseSetupErr == nil && baseRes.Status != 0 && !inScope)
	rerunEv := map[string]any{
		"event":                  "unreliable_check_rerun",
		"name":                   failed.Name,
		"pass":                   passN,
		"candidate_status":       failed.Status,
		"candidate_rerun_status": candRerun.Status,
		"unreliable":             unreliable,
	}
	if baseSetupErr != nil {
		rerunEv["base_setup_failed"] = true
		rerunEv["base_setup_error"] = baseSetupErr.Detail
		b.s.Puts(fmt.Sprintf("base rerun setup failed for check %s (%s): %s; base result not used",
			failed.Name, failed.Command, baseSetupErr.Detail))
	} else {
		rerunEv["base_status"] = baseRes.Status
	}
	b.Run.Event(rerunEv)
	if !unreliable {
		return false, failed, nil
	}
	rec := UnreliableCheck{
		Name:            failed.Name,
		Command:         failed.Command,
		Pass:            passN,
		CandidateStatus: failed.Status,
		CandidateRerun:  candRerun.Status,
		BaseStatus:      baseRes.Status,
		CandidateOutput: verify.Cap(failed.Output),
		BaseOutput:      verify.Cap(baseRes.Output),
	}
	ev := map[string]any{
		"event":                  "unreliable_check",
		"name":                   rec.Name,
		"command":                rec.Command,
		"pass":                   rec.Pass,
		"candidate_status":       rec.CandidateStatus,
		"candidate_rerun_status": rec.CandidateRerun,
	}
	if baseSetupErr != nil {
		rec.BaseSetupFailed = true
		rec.BaseSetupError = baseSetupErr.Detail
		ev["base_setup_failed"] = true
		ev["base_setup_error"] = rec.BaseSetupError
		b.s.Puts(fmt.Sprintf("unreliable check %s (%s): candidate=%d, candidate rerun=%d, base=setup failed (%s); continuing",
			rec.Name, rec.Command, rec.CandidateStatus, rec.CandidateRerun, rec.BaseSetupError))
	} else {
		ev["base_status"] = rec.BaseStatus
		b.s.Puts(fmt.Sprintf("unreliable check %s (%s): candidate=%d, candidate rerun=%d, base=%d; continuing",
			rec.Name, rec.Command, rec.CandidateStatus, rec.CandidateRerun, rec.BaseStatus))
	}
	b.UnreliableChecks = append(b.UnreliableChecks, rec)
	b.Run.Event(ev)
	out := failed.Output
	if candRerun.Status == 0 {
		out = verify.Cap(candRerun.Output)
	}
	return true, verify.CommandResult{Name: failed.Name, Command: failed.Command, Status: 0, Output: out}, nil
}

func (b *Attempt) runCheckCommand(command, dir string) (sys.Result, error) {
	if command == ":" {
		return sys.Result{}, nil
	}
	return b.s.Run(command, dir, sys.Options{Env: toolEnv(b.deps.Tools), KillGroupOnExit: true})
}

func (b *Attempt) runCheckOnBase(ctx context.Context, command string) (res sys.Result, baseSetupErr *sys.Error, err error) {
	if command == ":" {
		return sys.Result{}, nil, nil
	}
	dir, err := os.MkdirTemp("", "kogen-base-check-*")
	if err != nil {
		return sys.Result{}, nil, err
	}
	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()
	archive := filepath.Join(dir, "base.tar")
	if _, err := b.repo.OK("archive", "--format=tar", "--output="+archive, b.Start); err != nil {
		return sys.Result{}, nil, err
	}
	tree := filepath.Join(dir, "tree")
	if err := os.Mkdir(tree, 0o700); err != nil {
		return sys.Result{}, nil, err
	}
	if err := extractTar(archive, tree); err != nil {
		return sys.Result{}, nil, err
	}
	if err := ctx.Err(); err != nil {
		return sys.Result{}, nil, err
	}
	if len(b.Config.Setup) > 0 {
		ready := &verify.Readiness{Root: b.Root, Repo: b.repo, Config: b.Config, Tools: b.deps.Tools}
		if serr := ready.Setup(ctx, b.s, tree, false); serr != nil {
			if se, ok := setupFailed(serr); ok {
				return sys.Result{}, se, nil
			}
			return sys.Result{}, nil, serr
		}
		if err := ctx.Err(); err != nil {
			return sys.Result{}, nil, err
		}
	}
	res, err = b.runCheckCommand(command, tree)
	return res, nil, err
}

func extractTar(archivePath, destDir string) (err error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, f.Close())
	}()
	cleanDest := filepath.Clean(destDir) + string(filepath.Separator)
	tr := tar.NewReader(f)
	for {
		hdr, rerr := tr.Next()
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return rerr
		}
		if hdr.Name == "" || hdr.Name == "." || hdr.Name == "pax_global_header" {
			continue
		}
		target := filepath.Join(destDir, hdr.Name)
		if target != filepath.Clean(destDir) && !strings.HasPrefix(target, cleanDest) {
			return fmt.Errorf("archive path escapes destination: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, hdr.FileInfo().Mode().Perm()|0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, hdr.FileInfo().Mode().Perm())
			if err != nil {
				return err
			}
			_, cerr := io.Copy(out, tr)
			if err := errors.Join(cerr, out.Close()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		}
	}
}
