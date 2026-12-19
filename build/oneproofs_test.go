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
