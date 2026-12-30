package build

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestOneTimeProofs(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []project.Check
	}{
		{"no section", "# T\n\n- a: `true`\n", nil},
		{"valid lines", "# T\n\n## One-time proofs\n- gone is absent: `test ! -e gone.txt`\n- no excerpts: `! grep -nE 'A|B' x.go`\n\n## Tests\n- c: `true`\n", []project.Check{{Name: "gone is absent", Run: "test ! -e gone.txt"}, {Name: "no excerpts", Run: "! grep -nE 'A|B' x.go"}}},
		{"invalid lines skipped", "## One-time proofs\n- no command\n- empty: ``\n* star: `true`\n- ok: `true`\r\n", []project.Check{{Name: "ok", Run: "true"}}},
		{"colons in name and command", "## One-time proofs\n- url absent: `! grep -n 'http://example.com' a.go`\n- colon: name: `echo a: b`\n", []project.Check{{Name: "url absent", Run: "! grep -n 'http://example.com' a.go"}, {Name: "colon: name", Run: "echo a: b"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := oneTimeProofs(tc.text); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMissingAcceptanceAndPureRemoval(t *testing.T) {
	const slug = "fixture"
	const proofText = "# Remove\n\nSlug: fixture\nModel: not applicable\nAcceptance:\n\n## One-time proofs\n- gone absent: `test ! -e gone.txt`\n"
	const noProofText = "# Remove\n\nSlug: fixture\nModel: not applicable\nAcceptance:\n\n## One-time proofs\n- no command\n- empty: ``\n"
	const nonEmptyAccText = "# Remove\n\nSlug: fixture\nModel: not applicable\nAcceptance:\n- features/steps/other.js\n\n## One-time proofs\n- gone absent: `test ! -e gone.txt`\n"

	tests := []struct {
		name       string
		hasFeature bool
		intentText string
		wantErr    bool
		wantPure   bool
		wantSubstr string
	}{
		{"feature present without proofs", true, noProofText, false, false, ""},
		{"feature present with proofs", true, proofText, false, false, ""},
		{"pure removal valid", false, proofText, false, true, ""},
		{"absent feature with non-empty Acceptance list", false, nonEmptyAccText, true, false, project.FeaturePath(slug)},
		{"absent feature with no valid proof", false, noProofText, true, false, project.FeaturePath(slug)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, project.IntentDir(slug))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.hasFeature {
				if err := os.WriteFile(filepath.Join(root, project.FeaturePath(slug)), []byte("Feature: x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			intent, err := project.ReadIntent(root, slug, map[string][]byte{project.IntentMDPath(slug): []byte(tc.intentText)})
			if err != nil {
				t.Fatal(err)
			}
			err = missingAcceptance(root, slug, intent)
			if (err != nil) != tc.wantErr {
				t.Fatalf("missingAcceptance() err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				se, ok := sys.AsError(err)
				if !ok || se.Class != "intent" || se.Reason != "missing_acceptance" || se.Exit == 70 {
					t.Errorf("got error %+v, want non-internal intent/missing_acceptance refusal", err)
				}
				if !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Errorf("got error %q, want substring %q", err.Error(), tc.wantSubstr)
				}
			}
			st := &State{Root: root, Slug: slug, IntentText: tc.intentText}
			if got := st.pureRemoval(); got != tc.wantPure {
				t.Errorf("pureRemoval() = %v, want %v", got, tc.wantPure)
			}
		})
	}
}

func TestWithoutProofs(t *testing.T) {
	proofs := []project.Check{{Name: "gone absent", Run: "test ! -e gone.txt"}}
	cfgCheck := verify.CommandResult{Name: "unit", Command: "true", Status: 0}
	tests := []struct {
		name   string
		proofs []project.Check
		checks []verify.CommandResult
		wantOK bool
		wantN  int
	}{
		{"no proofs", nil, []verify.CommandResult{cfgCheck}, true, 1},
		{"matching passed tail", proofs, []verify.CommandResult{cfgCheck, {Name: "gone absent", Command: "test ! -e gone.txt", Status: 0}}, true, 1},
		{"missing tail", proofs, nil, false, 0},
		{"failed tail", proofs, []verify.CommandResult{cfgCheck, {Name: "gone absent", Command: "test ! -e gone.txt", Status: 1}}, false, 2},
		{"mismatched command", proofs, []verify.CommandResult{cfgCheck, {Name: "gone absent", Command: "true", Status: 0}}, false, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := verify.Pass{Checks: tc.checks}
			base, ok := withoutProofs(&p, tc.proofs)
			if ok != tc.wantOK || len(base.Checks) != tc.wantN {
				t.Errorf("got (len=%d, ok=%v), want (len=%d, ok=%v)", len(base.Checks), ok, tc.wantN, tc.wantOK)
			}
		})
	}
}

func TestOneTimeProofRecordsAndFailingLines(t *testing.T) {
	b := &Attempt{
		State: State{
			IntentText: "## One-time proofs\n- a absent: `test ! -e a`\n- b absent: `test ! -e b`\n- c absent: `test ! -e c`\n",
			LastPass: &verify.Pass{
				Checks: []verify.CommandResult{
					{Name: "a absent", Command: "test ! -e a", Status: 0},
					{Name: "b absent", Command: "test ! -e b", Status: 1},
				},
			},
		},
	}
	got := b.oneTimeProofRecords()
	want := []map[string]any{
		{"name": "a absent", "command": "test ! -e a", "outcome": "passed", "status": 0},
		{"name": "b absent", "command": "test ! -e b", "outcome": "failed", "status": 1},
		{"name": "c absent", "command": "test ! -e c", "outcome": "not_run"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("oneTimeProofRecords() = %#v, want %#v", got, want)
	}
	gotLines := b.failingOneTimeProofLines()
	wantLines := []string{"  one-time proof b absent (test ! -e b): failed, exit status 1"}
	if !reflect.DeepEqual(gotLines, wantLines) {
		t.Errorf("failingOneTimeProofLines() = %#v, want %#v", gotLines, wantLines)
	}
}

func TestRunProofsGuardsAndCap(t *testing.T) {
	root := t.TempDir()
	s := sys.New()
	var errBuf strings.Builder
	s.Stderr = &errBuf
	b := &Attempt{
		State: State{
			Root:       root,
			IntentText: "## One-time proofs\n- big: `head -c 1200000 /dev/zero | tr '\\0' 'a'`\n- fail: `exit 3`\n",
		},
		s: s,
	}
	dirty := verify.Pass{Clean: false, Tree: "abc"}
	if err := b.runProofs(context.Background(), &dirty); err != nil {
		t.Fatal(err)
	}
	if len(dirty.Checks) != 0 {
		t.Errorf("dirty pass ran %d proofs, want 0", len(dirty.Checks))
	}

	clean := verify.Pass{Clean: true, Green: true, Tree: "abc"}
	if err := b.runProofs(context.Background(), &clean); err != nil {
		t.Fatal(err)
	}
	if clean.Green || len(clean.Checks) != 2 || !reflect.DeepEqual(clean.Failing, []string{"fail"}) {
		t.Fatalf("got Green=%v len(Checks)=%d Failing=%v, want false 2 [fail]", clean.Green, len(clean.Checks), clean.Failing)
	}
	if !strings.Contains(clean.Checks[0].Output, "cut in the run log") {
		t.Errorf("proof output was not capped: got %d bytes", len(clean.Checks[0].Output))
	}
}

// checkoutReviewer records what each call of the independent review was given and runs that
// review unchanged.
type checkoutReviewer struct {
	t     *testing.T
	root  string
	calls *[]string
}

func (r checkoutReviewer) observe(call string, in review.Input) {
	*r.calls = append(*r.calls, call)
	if in.Candidate.Root != r.root {
		r.t.Errorf("%s candidate root: got %q, want the checkout %q", call, in.Candidate.Root, r.root)
	}
	if _, err := review.MaterialOf(in); err != nil {
		r.t.Errorf("review.MaterialOf on the %s input: got %v, want success", call, err)
	}
}

func (r checkoutReviewer) Review(ctx context.Context, in review.Input, env review.Env) (review.Result, error) {
	r.observe("review", in)
	return review.Independent{}.Review(ctx, in, env)
}

func (r checkoutReviewer) Resume(ctx context.Context, in review.Input, env review.Env) (review.Result, error) {
	r.observe("resume", in)
	return review.Independent{}.Resume(ctx, in, env)
}

func TestPureRemovalReviewReadsTheCheckout(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.write("gone.txt", "to be removed\n")
	e.run("git", "add", "gone.txt")
	e.run("git", "commit", "-qm", "add gone.txt")
	for _, rel := range []string{project.FeaturePath(testSlug), stepsFile} {
		if err := os.Remove(filepath.Join(e.root, rel)); err != nil {
			t.Fatal(err)
		}
	}
	e.write(project.IntentMDPath(testSlug), "# Remove gone file\n\nSlug: fixture\nModel: not applicable — pure removal\nAcceptance:\n\nRemove gone.txt.\n\n"+
		"## One-time proofs\n- gone file is absent: `test ! -e gone.txt`\n\n## Tests\n- none: pure removal\n\n## Source comparison\n- addressed: remove gone.txt\n\n## Feasibility\n- none\n")
	feature := "# model: none — pure file removal\nFeature: Remove gone file\n  Scenario: gone.txt is removed\n    When I check gone.txt\n    Then gone.txt does not exist\n"
	passReport := e.writeReportFile("pass.ndjson", project.FeaturePath(testSlug), feature, "PASSED")
	failReport := e.writeReportFile("fail.ndjson", project.FeaturePath(testSlug), feature, "FAILED")
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Acceptance.Run = `if [ ! -e gone.txt ]; then cp ` + passReport + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 0; else cp ` + failReport + ` "$KOGEN_ACCEPTANCE_REPORT"; exit 1; fi`
	e.write(".kogen/project.yaml", project.RenderConfig(cfg))
	e.gitOut("add", ".kogen/project.yaml")
	e.gitOut("commit", "-qm", "acceptance for removal")
	e.approve()

	var calls []string
	observed := delegate{reviewer: checkoutReviewer{t: t, root: e.root, calls: &calls}}
	f := e.prov
	f.then(
		f.calls("shell", map[string]any{"command": "rm gone.txt"}),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}),
		f.calls("write_file", map[string]any{"path": project.FeaturePath(testSlug), "content": feature}),
		f.calls("finish", map[string]any{"summary": "removed"}),
		submit(f, "changes", finding("blocking", "Original unresolved requirement")),
	)
	first := e.build(func(in *Input) { in.Reviewer = observed })
	contains(t, "first Build output", first.shown(), "candidate/review_blocked:")
	contains(t, "first Build output", first.shown(), "app.txt:1: Original unresolved requirement")

	f.then(f.calls(writeApp("repaired\n")...),
		submit(f, "approve", finding("note", "repaired by the review")),
		submit(f, "approve", finding("note", "repaired by the review")))
	resumed := e.resume(e.onlyRun(), func(in *ResumeInput) { in.Reviewer = observed })
	if resumed.exit != 0 {
		t.Fatalf("resumed Build exit: got %d, want 0\n%s", resumed.exit, resumed.shown())
	}
	if want := []string{"review", "resume"}; !reflect.DeepEqual(calls, want) {
		t.Errorf("reviewer calls: got %v, want %v", calls, want)
	}
	eq(t, "committed app.txt", e.gitOut("show", "HEAD:app.txt"), "repaired")
	if _, err := os.Lstat(filepath.Join(e.root, project.FeaturePath(testSlug))); err != nil {
		t.Errorf("acceptance.feature in the checkout after the Build: got %v, want it present", err)
	}
}
