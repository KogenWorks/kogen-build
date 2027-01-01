package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/KogenAI/kogen-loop/sys"
)

func (e *env) provide(path, content string) {
	e.t.Helper()
	sum := sha256.Sum256([]byte(content))
	list, err := json.Marshal(map[string]string{path: hex.EncodeToString(sum[:])})
	if err != nil {
		e.t.Fatal(err)
	}
	e.write(".git/kogen-provided/"+testSlug+".json", string(list))
}

const providedBytes = "\x89PNG\x00\x01\n"

func TestBuildCommitsAProvidedFile(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.prov.then(landScript(e.prov)...)
	start := e.head()
	e.write("public/og.png", providedBytes)
	e.provide("public/og.png", providedBytes)
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s\n%s", a.exit, a.err, a.out, a.errs)
	}
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
	eq(t, "committed", e.gitOut("diff", "--name-only", start, "HEAD", "--", "public"), "public/og.png")
	eq(t, "bytes", e.read("public/og.png"), providedBytes)
	eq(t, "status", e.gitOut("status", "--porcelain"), "?? .kogen/intents/")
}

func TestBuildNeverCommitsAProvidedFileTheBuilderEdited(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.prov.then(e.prov.calls("shell", map[string]any{"command": "printf other > public/og.png"}))
	e.prov.then(landScript(e.prov)...)
	e.write("public/og.png", providedBytes)
	e.provide("public/og.png", providedBytes)
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s\n%s", a.exit, a.err, a.out, a.errs)
	}
	eq(t, "committed", e.gitOut("show", "HEAD:public/og.png")+"\n", providedBytes)
}

func TestAFailedBuildAddsNoCommitAndTheNextOneAcceptsTheProvidedFile(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	start := e.head()
	e.write("public/og.png", providedBytes)
	e.provide("public/og.png", providedBytes)
	a := e.build()
	if a.exit == 0 {
		t.Fatal("landed without a builder")
	}
	eq(t, "head", e.head(), start)
	eq(t, "bytes", e.read("public/og.png"), providedBytes)
	e.prov.then(append(landScript(e.prov), landScript(e.prov)...)...)
	b := e.build()
	if b.exit != 0 || b.err != nil {
		t.Fatalf("exit %d err %v\n%s\n%s", b.exit, b.err, b.out, b.errs)
	}
	eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
}

func TestBuildRefusesAProvidedPathThatIsNotPlain(t *testing.T) {
	t.Parallel()
	paths := []string{
		".KOGEN/project.yaml", "../og.png", "public/../.kogen/project.yaml", "public/../.git/config",
		"sub/.kogen/x", "sub/.GIT/hooks/pre-commit", "public//og.png", "public/./og.png", "a\\b.png", "a\nb.png", ".",
	}
	for _, p := range paths {
		t.Run(strconv.Quote(p), func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.provide(p, providedBytes)
			a := e.build()
			eq(t, "exit", a.exit, 5)
			contains(t, "output", a.shown(), "environment/provided_files: "+strconv.Quote(p)+" cannot be a provided file\n")
			if len(e.runIDs()) != 0 || e.prov.count() != 0 {
				t.Fatalf("a run or request exists: %v %d", e.runIDs(), e.prov.count())
			}
		})
	}
}

func TestBuildRefusesAProvidedListItCannotHonour(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		prep func(e *env)
		want string
	}{
		{"missing", func(e *env) { e.provide("public/og.png", providedBytes) }, "environment/provided_files: public/og.png is missing or is not the provided file; fetch the files again\n"},
		{"changed", func(e *env) {
			e.write("public/og.png", "other")
			e.provide("public/og.png", providedBytes)
		}, "environment/provided_files: public/og.png is missing or is not the provided file; fetch the files again\n"},
		{"null list", func(e *env) { e.write(".git/kogen-provided/"+testSlug+".json", "null") }, "environment/provided_files: the list of provided files for fixture is not an object of paths and SHA-256 sums\n"},
		{"behind a symlinked folder", func(e *env) {
			e.write("real/og.png", providedBytes)
			if err := os.Symlink("real", filepath.Join(e.root, "public")); err != nil {
				e.t.Fatal(err)
			}
			e.provide("public/og.png", providedBytes)
		}, "environment/provided_files: public/og.png is missing or is not the provided file; fetch the files again\n"},
		{"not listed", func(e *env) {
			e.write("public/og.png", providedBytes)
			e.write("public/other.png", providedBytes)
			e.provide("public/og.png", providedBytes)
		}, "environment/dirty_tree: 1 changed path(s) are not part of an Intent; commit, stash or discard them first\n  public/other.png\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			c.prep(e)
			a := e.build()
			eq(t, "exit", a.exit, 5)
			if _, ok := sys.AsError(a.err); !ok {
				t.Fatalf("err %v", a.err)
			}
			contains(t, "output", a.shown(), c.want)
			if len(e.runIDs()) != 0 || e.prov.count() != 0 {
				t.Fatalf("a run or request exists: %v %d", e.runIDs(), e.prov.count())
			}
		})
	}
}
