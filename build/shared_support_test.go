package build

import (
	"encoding/json"
	"strings"
	"testing"
)

// supportRun commits the baseline files, runs one scripted native Build writing the given
// files, and returns the landed summary and the first request the provider received.
func supportRun(t *testing.T, readme string, committed, written map[string]string) (string, string) {
	t.Helper()
	e := newEnv(t)
	e.write("README.md", readme)
	add := []string{"README.md"}
	for p, c := range committed {
		e.write(p, c)
		add = append(add, p)
	}
	e.run("git", append([]string{"add"}, add...)...)
	e.run("git", "commit", "-q", "--allow-empty", "-m", "support baseline")
	e.approve()
	var pairs []any
	for p, c := range written {
		pairs = append(pairs, "write_file", map[string]any{"path": p, "content": c})
	}
	e.prov.then(e.prov.calls(pairs...))
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s\n%s", a.exit, a.err, a.out, a.errs)
	}
	raw := e.prov.rawRequests()
	if len(raw) == 0 {
		t.Fatal("the provider received no request")
	}
	return a.out.String(), string(raw[0])
}

func supportLines(out string) []string {
	var found []string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "shared test support changed:") {
			found = append(found, l)
		}
	}
	return found
}

func TestBriefStatesSharedTestSupportRule(t *testing.T) {
	t.Parallel()
	_, request := supportRun(t, "# P\n", nil, map[string]string{"app.txt": "x\n"})
	for _, want := range []string{"Shared test support is not edited unless the Intent names it", "beside your own new test files", "byte-identical"} {
		if !strings.Contains(request, want) {
			t.Errorf("the brief lacks %q", want)
		}
	}
}

// reuseTestPhrases are the pinned phrases of the brief's reuse guidance, in their pinned order.
var reuseTestPhrases = []string{
	"Find the existing test nearest the affected behavior first",
	"add a test only for a distinct, uncovered contract or regression",
	"delete the obsolete branches, helpers and tests that only served that behavior",
	"keep still-supported paths, negative tests, consumer contracts",
	"Do not add a compatibility branch or a second implementation just to keep a stale assertion green",
	"run the smallest relevant check and preserve its exit status",
	"Do not repeat an unchanged full suite by default",
}

// reuseTestSpan checks that text states every pinned phrase exactly once and in order, and
// returns the passage from the first phrase to the end of the last.
func reuseTestSpan(t *testing.T, who, text string) string {
	t.Helper()
	from, at := -1, 0
	for i, lit := range reuseTestPhrases {
		if n := strings.Count(text, lit); n != 1 {
			t.Fatalf("%s states %q %d times, want once", who, lit, n)
		}
		idx := strings.Index(text, lit)
		if idx < at {
			t.Fatalf("%s states %q out of order", who, lit)
		}
		if i == 0 {
			from = idx
		}
		at = idx + len(lit)
	}
	return text[from:at]
}

func TestBriefAndExternalPromptStateReuseGuidance(t *testing.T) {
	t.Parallel()
	_, request := supportRun(t, "# P\n", nil, map[string]string{"app.txt": "x\n"})
	var req map[string]any
	if err := json.Unmarshal([]byte(request), &req); err != nil {
		t.Fatal(err)
	}
	native := reuseTestSpan(t, "the first native builder request", plainText(req))

	e := newEnv(t)
	e.useRoles(true, false)
	provide, fx := withClaudeProcess(t, e)
	if a := e.build(provide); a.exit != 0 || a.err != nil {
		t.Fatalf("external: exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	external := strings.Replace(reuseTestSpan(t, "the first external builder prompt", fx.Prompt(t, 1)), "Then call finish so Kogen's", "Kogen's", 1)
	if external != native {
		t.Fatalf("the external guidance differs from the native guidance:\nexternal: %q\nnative: %q", external, native)
	}
}

func TestSummaryNamesChangedSharedTestSupport(t *testing.T) {
	t.Parallel()
	readme := "# P\n\nShared test support: (test/support/a.rb), test/support/b.rb;\n"
	out, _ := supportRun(t, readme,
		map[string]string{"test/support/a.rb": "1\n", "test/support/b.rb": "1\n", "test/support/c.rb": "1\n", "Gemfile": "1\n"},
		map[string]string{"test/support/b.rb": "2\n", "test/support/a.rb": "2\n", "test/support/c.rb": "2\n", "Gemfile": "2\n", "app.txt": "x\n"})
	got := supportLines(out)
	if len(got) != 1 || got[0] != "  shared test support changed: test/support/a.rb, test/support/b.rb" {
		t.Fatalf("lines = %q\n%s", got, out)
	}
}

func TestSummaryFallsBackToRequiredFirstFilesAndManifests(t *testing.T) {
	t.Parallel()
	out, _ := supportRun(t, "# P\n",
		map[string]string{
			"test/a_test.rb":      "# c\nrequire \"test_helper\"\nrequire_relative \"other\"\n",
			"test/test_helper.rb": "require_relative 'support/s'\nrequire 'minitest/autorun'\n",
			"test/support/s.rb":   "require_relative \"../lib_x\"\n",
			"test/lib_x.rb":       "1\n",
			"test/other.rb":       "1\n",
			"go.mod":              "module x\n",
		},
		map[string]string{
			"test/a_test.rb":      "changed\n",
			"test/test_helper.rb": "changed\n",
			"test/support/s.rb":   "changed\n",
			"test/lib_x.rb":       "changed\n",
			"test/other.rb":       "changed\n",
			"go.mod":              "module y\n",
		})
	got := supportLines(out)
	want := "  shared test support changed: go.mod, test/lib_x.rb, test/support/s.rb, test/test_helper.rb"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("lines = %q\n%s", got, out)
	}
}

func TestSummaryHasNoSharedSupportLineForNewFiles(t *testing.T) {
	t.Parallel()
	readme := "# P\n\n`test/support/a.rb` is test support.\n"
	out, _ := supportRun(t, readme, map[string]string{"test/support/a.rb": "1\n"},
		map[string]string{"test/new_test.rb": "1\n", "test/support/new.rb": "1\n", "app.txt": "x\n"})
	if got := supportLines(out); len(got) != 0 {
		t.Fatalf("unexpected lines %q", got)
	}
}
