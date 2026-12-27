package build

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/silencing"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestFormatAddedComments(t *testing.T) {
	var added []silencing.Comment
	for i := 1; i <= 50; i++ {
		added = append(added, silencing.Comment{Path: "a.go", Line: i, Text: fmt.Sprintf("// %d", i)})
	}
	intentPath := ".kogen/intents/fixture/intent.md"
	lines := strings.Split(formatAddedComments(intentPath, added), "\n")
	if len(lines) != silencingMaxPlaces+3 ||
		lines[0] != "a.go:1: // 1" ||
		lines[silencingMaxPlaces] != "... and 10 more" ||
		lines[silencingMaxPlaces+1] != commentsClosingSentence ||
		!strings.Contains(lines[silencingMaxPlaces+2], "report a blocker naming "+intentPath) ||
		!strings.Contains(lines[silencingMaxPlaces+2], "This change adds comments in <path>: <reason>.") {
		t.Fatalf("got %q", lines)
	}
}

func TestCheckAddedComments(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	repo := git.New(dir, nil)
	tree := func(text string) string {
		if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.OK("add", "-A"); err != nil {
			t.Fatal(err)
		}
		out, err := repo.OK("write-tree")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	if _, err := repo.OK("init", "-q"); err != nil {
		t.Fatal(err)
	}
	start := tree("package a\n")
	commented := tree("package a\n\n// two is two.\nvar two = 2\n")
	for _, tc := range []struct {
		intent, tree string
		green        bool
	}{
		{"", commented, false},
		{"", start, true},
		{"This change adds comments in a.go: the Intent asks for it.\n", commented, true},
	} {
		b := &Attempt{State: State{Slug: "fixture", Start: start, IntentText: tc.intent}, repo: repo}
		pass := verify.Pass{Clean: true, Green: true, Tree: tc.tree}
		if err := b.checkAddedComments(&pass); err != nil {
			t.Fatal(err)
		}
		if pass.Green != tc.green {
			t.Fatalf("intent %q: got green=%v, want %v", tc.intent, pass.Green, tc.green)
		}
		if !tc.green && (pass.Failing[0] != addedCommentsCheck ||
			!strings.HasPrefix(pass.Checks[0].Output, "a.go:3: // two is two.\n") ||
			!strings.Contains(pass.Checks[0].Output, project.IntentMDPath("fixture"))) {
			t.Fatalf("got %+v", pass)
		}
	}
}

func TestAddedCommentsNotHostOrPreFailing(t *testing.T) {
	pass := verify.Pass{
		N: 1,
		Checks: []verify.CommandResult{{
			Name:   addedCommentsCheck,
			Status: 1,
			Output: "a.go:3: // retry after out of memory",
		}},
		Failing: []string{addedCommentsCheck},
	}
	if hostFailed(pass) {
		t.Fatal("got hostFailed=true for added-comments with host-failure words, want false")
	}
	if hostFailedPass(pass) {
		t.Fatal("got hostFailedPass=true for added-comments with host-failure words, want false")
	}
	b := &Attempt{
		State: State{
			CheckBaseline: []verify.CommandResult{{Name: addedCommentsCheck, Status: 1}},
		},
	}
	if got := b.preFailingChecks(); len(got) != 0 {
		t.Fatalf("got preFailingChecks %+v, want empty", got)
	}
	if err := b.hostOrBaseStop(pass); err != nil {
		t.Fatalf("first pass hostOrBaseStop: %v", err)
	}
	pass.N = 2
	if err := b.hostOrBaseStop(pass); err != nil {
		t.Fatalf("second pass hostOrBaseStop: %v", err)
	}
}

func TestAddedCommentsBlockerNeedsRewrite(t *testing.T) {
	t.Parallel()
	intentPath := project.IntentMDPath(testSlug)

	t.Run("flagged path permission stops with request/needs_rewrite", func(t *testing.T) {
		t.Parallel()
		const perm = "This change adds comments in a.go: the Intent asks for a doc comment."
		e := newEnv(t)
		f := e.prov
		f.then(
			f.calls("write_file", map[string]any{"path": "a.go", "content": "package a\n\n// doc\nvar two = 2\n"}),
			f.calls("report_blocker", map[string]any{
				"paths":    []any{intentPath},
				"reason":   perm,
				"evidence": "added-comments refused a.go:3: // doc",
			}),
		)
		before := e.authority()
		a := e.build()
		if a.exit != 1 || a.err != nil {
			t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
		}
		out := a.out.String()
		id := e.onlyRun()
		contains(t, "stdout", out, "failed fixture: needs_rewrite (Build "+id+")\n")
		contains(t, "stdout", out, "request/needs_rewrite: BUILDER-REPORTED: the approved Intent asks for comments without permission; add to the request: "+perm+"\n")
		contains(t, "stdout", out, "  "+perm+"\n")
		res := e.result(id)
		eq(t, "outcome", res["outcome"], any("needs_rewrite"))
		if got := e.authority(); got != before {
			t.Fatal("head, index or approval changed")
		}
	})

	for name, reason := range map[string]string{
		"unflagged path permission": "This change adds comments in other.go: not flagged.",
		"prose without the line":    "the Intent asks for a doc comment in a.go",
	} {
		t.Run(name+" stays candidate/build_blocked", func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			f := e.prov
			f.then(
				f.calls("write_file", map[string]any{"path": "a.go", "content": "package a\n\n// doc\nvar two = 2\n"}),
				f.calls("report_blocker", map[string]any{
					"paths":    []any{intentPath},
					"reason":   reason,
					"evidence": "added-comments refused a.go:3: // doc",
				}),
			)
			a := e.build()
			if a.exit != 1 || a.err != nil {
				t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
			}
			out := a.out.String()
			id := e.onlyRun()
			contains(t, "stdout", out, "failed fixture: build_blocked (Build "+id+")\n")
			contains(t, "stdout", out, "candidate/build_blocked:")
			res := e.result(id)
			eq(t, "outcome", res["outcome"], any("build_blocked"))
		})
	}
}
