package consumes

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// kogen-build reads whether an approval records scenario results through the cached readiness
// evidence: a checkout without any is a plain miss.
func TestReadinessCachedWithoutEvidence(t *testing.T) {
	var _ func(*verify.Readiness, *sys.Session, string) *verify.Ready = (*verify.Readiness).Cached
	var _ []verify.ScenarioResult = verify.Ready{}.Scenarios

	p := newProj(t)
	s, _ := p.session()
	r := &verify.Readiness{Root: p.root, Repo: p.repo, Config: p.cfg}
	if got := r.Cached(s, slug); got != nil {
		t.Errorf("verify.Readiness.Cached = %+v, want nil without evidence", got)
	}
}

// kogen-build runs the acceptance alone in a scratch copy, with no evidence or log sink, and
// reads each scenario's name and status.
func TestRunAcceptanceAlone(t *testing.T) {
	var _ func(context.Context, *sys.Session, string, verify.Tools, string, string, string, verify.Evidence, verify.Logger) (verify.Acceptance, error) = verify.RunAcceptance

	p := newProj(t)
	s, _ := p.session()
	p.write("app.txt", "red\n")
	acc, err := verify.RunAcceptance(context.Background(), s, p.root, verify.Tools{}, slug, p.cfg.Acceptance.Run,
		filepath.Join(t.TempDir(), "report", "report.ndjson"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(acc.Scenarios) != 2 || acc.Scenarios[0].Status != "failed" || acc.Scenarios[1].Name != "Later" || len(acc.Problems) != 2 {
		t.Errorf("verify.RunAcceptance = %+v, want two failed scenarios and their problems", acc)
	}
}
