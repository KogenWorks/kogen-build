package build

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestContainsSecret(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want bool
	}{
		{name: "pem rsa private key", text: "-----BEGIN " + "RSA PRIVATE KEY-----", want: true},
		{name: "pem generic private key", text: "-----BEGIN " + "PRIVATE KEY-----", want: true},
		{name: "pem openssh private key", text: "-----BEGIN " + "OPENSSH PRIVATE KEY-----", want: true},
		{name: "pem pgp private key block", text: "-----BEGIN " + "PGP PRIVATE KEY BLOCK-----", want: true},
		{name: "pgp signature is not secret", text: "-----BEGIN PGP SIGNATURE-----", want: false},
		{name: "aws access key id", text: "id = \"" + "AKIA" + "IOSFODNN7EXAMPLE\"", want: true},
		{name: "github classic token", text: "tok = \"" + "ghp_" + strings.Repeat("a1B2", 9) + "\"", want: true},
		{name: "github fine grained token", text: "tok = \"" + "github_pat_" + strings.Repeat("x9", 12) + "\"", want: true},
		{name: "gitlab pat", text: "tok = \"" + "glpat-" + strings.Repeat("a1b2", 6) + "\"", want: true},
		{name: "slack token", text: "tok = \"" + "xoxb-" + "1234567890-abcdef" + "\"", want: true},
		{name: "stripe live key", text: "k = \"" + "sk_live_" + strings.Repeat("a1", 12) + "\"", want: true},
		{name: "sk api key", text: "k = \"" + "sk-proj-" + strings.Repeat("z9", 12) + "\"", want: true},
		{name: "google api key", text: "k = \"" + "AIza" + strings.Repeat("A", 35) + "\"", want: true},
		{name: "bearer token", text: "Authorization: Bearer " + strings.Repeat("ab12", 6), want: true},
		{name: "url with credentials", text: "postgres://alice:s3cr3t@db.example.com/app", want: true},
		{name: "password assignment", text: "password = \"supersecret123\"", want: true},
		{name: "api key assignment", text: "api_key: 'abcdef123456'", want: true},
		{name: "empty password", text: "password = \"\"", want: false},
		{name: "password var reference", text: "password = os.Getenv(\"DB_PASS\")", want: false},
		{name: "plain text", text: "hello world", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containsSecret("app.go", tc.text); got != tc.want {
				t.Fatalf("containsSecret: got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestContainsSecretAllowsSyntheticAssignmentsOnlyInTestPaths(t *testing.T) {
	t.Parallel()
	assign := func(name, value string) string { return name + " = \"" + value + "\"" }
	synthetic := assign("password", "synthetic-pass-123")
	cases := []struct {
		name string
		path string
		text string
		want bool
	}{
		{name: "steps directory", path: "features/steps/a.js", text: synthetic},
		{name: "nested testdata", path: "build/testdata/x/a.txt", text: assign("password", "my-PLACEHOLDER-value")},
		{name: "fixtures directory", path: "fixtures/a.txt", text: assign("passwd", "Dummy-value-123")},
		{name: "go test file", path: "pkg/db_test.go", text: assign("api_key", "Example-key-123")},
		{name: "js test file", path: "web/db.test.js", text: assign("access_token", "FAKE-token-123")},
		{name: "spec file", path: "web/db.spec.ts", text: assign("auth_token", "fake-token-456")},
		{name: "spec steps directory", path: "spec/steps/a.rb", text: synthetic},
		{name: "spec features directory", path: "app/spec/features/a.rb", text: synthetic},
		{name: "test directory", path: "test/a.rb", text: synthetic},
		{name: "nested tests directory", path: "pkg/tests/helpers/a.py", text: synthetic},
		{name: "mixed case marker", path: "test/a.rb", text: assign("password", "Synthetic-long-password-81!")},
		{name: "spec directory outside steps and features", path: "spec/a.rb", text: synthetic, want: true},
		{name: "directory ending in test", path: "mytest/a.rb", text: synthetic, want: true},
		{name: "directory ending in tests", path: "mytests/a.rb", text: synthetic, want: true},
		{name: "file named test", path: "app/test", text: synthetic, want: true},
		{name: "real value in test directory", path: "test/a.rb", text: assign("secret", "hunter2hunter2"), want: true},
		{name: "source file", path: "app/config.go", text: synthetic, want: true},
		{name: "similar directory", path: "myfixtures/a.txt", text: synthetic, want: true},
		{name: "similar file name", path: "app/latest.go", text: synthetic, want: true},
		{name: "directory named like test file", path: "a.spec.d/config.go", text: synthetic, want: true},
		{name: "real value in test file", path: "pkg/db_test.go", text: assign("secret", "hunter2hunter2"), want: true},
		{name: "real value beside synthetic", path: "pkg/db_test.go", text: synthetic + "; " + assign("secret", "hunter2hunter2"), want: true},
		{name: "github token with marker", path: "features/steps/a.js", text: assign("tok", "ghp_"+"synthetic"+strings.Repeat("a1B2", 9)), want: true},
		{name: "stripe key with marker", path: "testdata/a.txt", text: assign("secret", "sk_live_"+"fake"+strings.Repeat("a1", 12)), want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containsSecret(tc.path, tc.text); got != tc.want {
				t.Fatalf("containsSecret(%q): got %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestContainsSecretAllowsPlaceholderPasswords(t *testing.T) {
	t.Parallel()
	address := func(password string) string {
		return "postgres://" + "admin:" + password + "@" + "db.internal.test/app"
	}
	assign := func(value string) string { return "password" + " = \"" + value + "\"" }
	real := "Tr7vQz9mLp2x"
	cases := []struct {
		name string
		path string
		text string
		want bool
	}{
		{name: "angle name in address", path: "README.md", text: address("<database-password>")},
		{name: "word password in address", path: "app.go", text: address("password")},
		{name: "variable in address", path: "app.sh", text: address("$DB_PASSWORD")},
		{name: "braced variable assigned", path: "app.sh", text: assign("${DB_PASSWORD}")},
		{name: "angle name assigned", path: "app.go", text: assign("<database-password>")},
		{name: "word password assigned", path: "app.go", text: assign("password")},
		{name: "made-up address in test", path: "pkg/db_test.go", text: address("my-fixture-pass")},
		{name: "fixture assigned in test", path: "features/steps/a.js", text: assign("fixture")},
		{name: "fixture assigned in source", path: "app.go", text: assign("fixture"), want: true},
		{name: "made-up address in source", path: "app.go", text: address("dummy-pass"), want: true},
		{name: "capitalised word", path: "app.go", text: assign("Password"), want: true},
		{name: "variable with default", path: "app.sh", text: address("${DB_PASSWORD:-" + real + "}"), want: true},
		{name: "real password starting as placeholder", path: "app.go", text: address("password@" + real), want: true},
		{name: "real address after placeholder", path: "app.go", text: address("password") + "," + address(real), want: true},
		{name: "real assignment after placeholder address", path: "app.go", text: address("password") + " " + assign(real), want: true},
		{name: "cloud key glued to marker", path: "test/a.rb", text: "AKIA" + strings.Repeat("Q7", 8) + "fixture", want: true},
		{name: "token joined to marker", path: "test/a.rb", text: "fixture_" + "ghp_" + strings.Repeat("a1B2", 9), want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containsSecret(tc.path, tc.text); got != tc.want {
				t.Fatalf("containsSecret(%q): got %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

type reviewsBeforeRepairCounter struct {
	approveWithoutReview
	reviews *int
}

func (r reviewsBeforeRepairCounter) Review(ctx context.Context, b *Attempt, pass verify.Pass) (Approved, error) {
	*r.reviews++
	return r.approveWithoutReview.Review(ctx, b, pass)
}

func TestBuildReportsPrivateInfoForRepairBeforeReview(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	key := "-----BEGIN " + "RSA PRIVATE KEY-----"
	reviews, reviewsAtRepair := 0, -1
	feedback := ""
	repair := e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"})
	e.prov.then(
		e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n" + key + "\n"}),
		func(w http.ResponseWriter, r *http.Request) {
			reviewsAtRepair = reviews
			input := e.prov.requests()[1]["input"].([]any)
			feedback = input[len(input)-1].(map[string]any)["content"].(string)
			repair(w, r)
		},
	)
	start := e.head()
	a := e.build(func(in *Input) { in.Deps.Reviewer = reviewsBeforeRepairCounter{reviews: &reviews} })
	eq(t, "exit", a.exit, 0)
	eq(t, "reviews at repair", reviewsAtRepair, 0)
	eq(t, "reviews", reviews, 1)
	contains(t, "feedback", feedback, "app.txt:2: secret")
	lacks(t, "feedback", feedback, key)
	if e.head() == start {
		t.Fatal("got no commit, want the repaired candidate committed")
	}
}

func TestContainsPersonalPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want bool
	}{
		{name: "macos named user", text: "/Users/alice/src/main.go", want: true},
		{name: "linux named user", text: "/home/bob/.config/app", want: true},
		{name: "windows backslash named user", text: `C:\Users\carol\Documents\notes.txt`, want: true},
		{name: "windows slash named user", text: "D:/Users/dave/project", want: true},
		{name: "file url macos", text: "file:///Users/alice/test.txt", want: true},
		{name: "example user macos", text: "/Users/example/src/main.go", want: false},
		{name: "user placeholder linux", text: "/home/user/src/main.go", want: false},
		{name: "example user windows", text: `C:\Users\example\file.txt`, want: false},
		{name: "user placeholder windows", text: `C:\Users\user\file.txt`, want: false},
		{name: "case insensitive example", text: "/Users/EXAMPLE/file.txt", want: false},
		{name: "example then named user same line", text: "/Users/example/a /Users/alice/b", want: true},
		{name: "relative subpath not home", text: "foo/home/alice/bar", want: false},
		{name: "plain path", text: "/opt/app/bin/server", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containsPersonalPath(tc.text); got != tc.want {
				t.Fatalf("containsPersonalPath(%q): got %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestContainsPrivateNetwork(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want bool
	}{
		{name: "rfc1918 10", text: "connect to 10.0.1.5:5432", want: true},
		{name: "rfc1918 172.16", text: "host=172.16.0.10", want: true},
		{name: "rfc1918 172.31", text: "host=172.31.255.1", want: true},
		{name: "rfc1918 192.168", text: "http://192.168.1.42/api", want: true},
		{name: "link local ipv4", text: "169.254.169.254", want: true},
		{name: "cgnat ipv4", text: "100.64.0.1", want: true},
		{name: "ipv6 ula fc00", text: "addr = fc00::1", want: true},
		{name: "ipv6 ula fd00", text: "http://[fd12:3456:789a::1]:8080", want: true},
		{name: "ipv6 link local", text: "fe80::1", want: true},
		{name: "ipv4 mapped ipv6 private", text: "::ffff:192.168.1.1", want: true},
		{name: "public dns", text: "8.8.8.8 and 1.1.1.1", want: false},
		{name: "outside 172 range low", text: "172.15.0.1", want: false},
		{name: "outside 172 range high", text: "172.32.0.1", want: false},
		{name: "loopback ipv4", text: "127.0.0.1", want: false},
		{name: "loopback ipv6", text: "::1", want: false},
		{name: "version string", text: "1.10.0.0.1", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containsPrivateNetwork(tc.text); got != tc.want {
				t.Fatalf("containsPrivateNetwork(%q): got %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestContainsPrivateWord(t *testing.T) {
	t.Parallel()
	words := []string{"velvet", "secret project", "čelik"}
	cases := []struct {
		name string
		text string
		want bool
	}{
		{name: "exact lowercase", text: "hello velvet world", want: true},
		{name: "uppercase", text: "VELVET", want: true},
		{name: "hyphen boundary", text: "my-velvet-app", want: true},
		{name: "punctuation boundary", text: "use velvet.", want: true},
		{name: "substring inside word", text: "velveteen", want: false},
		{name: "underscore joined", text: "foo_velvet_bar", want: false},
		{name: "multi word phrase any case", text: "this is Secret Project alpha", want: true},
		{name: "unicode word", text: "novi čelik ovdje", want: true},
		{name: "unrelated", text: "ordinary text", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containsPrivateWord(tc.text, words); got != tc.want {
				t.Fatalf("containsPrivateWord(%q): got %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestLoadPrivateWords(t *testing.T) {
	t.Parallel()
	t.Run("missing file returns empty", func(t *testing.T) {
		words, err := loadPrivateWords(t.TempDir())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(words) != 0 {
			t.Fatalf("got %v, want empty", words)
		}
	})
	t.Run("reads and normalizes lines", func(t *testing.T) {
		home := t.TempDir()
		dir := filepath.Join(home, ".kogen")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "private-words.txt"), []byte("  Acme \n\nSecret Project\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		words, err := loadPrivateWords(home)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(words) != 2 || words[0] != "acme" || words[1] != "secret project" {
			t.Fatalf("got %v, want [acme secret project]", words)
		}
	})
	t.Run("unreadable path returns error", func(t *testing.T) {
		home := t.TempDir()
		dir := filepath.Join(home, ".kogen", "private-words.txt")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := loadPrivateWords(home); err == nil {
			t.Fatal("expected error reading directory as private words file")
		}
	})
}

func TestBuildRefusesPrivateKeyInSourceFile(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	key := "-----BEGIN " + "RSA PRIVATE KEY-----"
	f := e.prov
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\nline2\n" + key + "\n"}))
	for range 8 {
		f.then(f.calls("finish", map[string]any{"summary": "done"}))
	}
	start := e.head()
	a := e.build()
	eq(t, "exit", a.exit, 1)
	out := a.out.String()
	contains(t, "stdout", out, "app.txt:3: secret")
	lacks(t, "stdout", out, key)
	eq(t, "head", e.head(), start)
	contains(t, "app.txt kept", e.read("app.txt"), "candidate")
	if _, err := os.Stat(project.ApprovalPath(e.root, testSlug)); err != nil {
		t.Fatal("approval must remain when commit is refused")
	}
}

func TestBuildRefusesPersonalPathInTestAndPrivateIPInIntent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	personalPath := "/Users/alice/projects/secret"
	privateIP := "192.168.10.25"
	orig := e.read(".kogen/intents/" + testSlug + "/intent.md")
	e.write(".kogen/intents/"+testSlug+"/intent.md", orig+"\n## Request\nReach host "+privateIP+"\n")
	e.approve()
	f := e.prov
	f.then(f.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		"write_file", map[string]any{"path": "sample_test.txt", "content": "ok\n" + personalPath + "\n"},
	))
	start := e.head()
	a := e.build()
	eq(t, "exit", a.exit, 1)
	out := a.out.String()
	contains(t, "stdout", out, "sample_test.txt:2: personal path")
	contains(t, "stdout", out, ".kogen/intents/"+testSlug+"/intent.md:20: private network address")
	lacks(t, "stdout", out, personalPath)
	lacks(t, "stdout", out, privateIP)
	eq(t, "head", e.head(), start)
}

func TestBuildRefusesPrivateWordWithoutLeakingIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	word := "OrchidNebula"
	kogenDir := filepath.Join(e.home, ".kogen")
	if err := os.MkdirAll(kogenDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kogenDir, "private-words.txt"), []byte(word+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := e.prov
	f.then(f.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"},
		"write_file", map[string]any{"path": strings.ToLower(word) + ".txt", "content": "ok\n"},
		"write_file", map[string]any{"path": "notes.txt", "content": "hello " + strings.ToLower(word) + "\n"},
	))
	for range 8 {
		f.then(f.calls("finish", map[string]any{"summary": "done"}))
	}
	start := e.head()
	a := e.build()
	eq(t, "exit", a.exit, 1)
	out := a.out.String()
	contains(t, "stdout", out, "file name: private word")
	contains(t, "stdout", out, "notes.txt:1: private word")
	lacks(t, "stdout", out, word)
	lacks(t, "stdout", out, strings.ToLower(word))
	eq(t, "head", e.head(), start)
}

func TestBuildRefusesPrivateWordInCommitMessage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	word := "TitaniumQuill"
	kogenDir := filepath.Join(e.home, ".kogen")
	if err := os.MkdirAll(kogenDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kogenDir, "private-words.txt"), []byte(word+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	orig := e.read(".kogen/intents/" + testSlug + "/intent.md")
	updated := strings.Replace(orig, "# Preserve the fixture", "# Preserve "+word+" fixture", 1)
	e.write(".kogen/intents/"+testSlug+"/intent.md", updated)
	e.approve()
	e.prov.then(landScript(e.prov)...)
	start := e.head()
	a := e.build()
	eq(t, "exit", a.exit, 1)
	out := a.out.String()
	contains(t, "stdout", out, "commit message: private word")
	lacks(t, "stdout", out, word)
	lacks(t, "stdout", out, strings.ToLower(word))
	eq(t, "head", e.head(), start)
}

func TestBuildRefusesWhenPrivateWordsFileCannotBeRead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	badPath := filepath.Join(e.home, ".kogen", "private-words.txt")
	if err := os.MkdirAll(badPath, 0o700); err != nil {
		t.Fatal(err)
	}
	e.prov.then(landScript(e.prov)...)
	start := e.head()
	a := e.build()
	eq(t, "exit", a.exit, 1)
	contains(t, "stdout", a.out.String(), "cannot read private words file")
	eq(t, "head", e.head(), start)
}

func TestBuildCommitsWhenExistingRepoLinesHoldPrivateInfoOrExamplePaths(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	word := "CobaltLantern"
	kogenDir := filepath.Join(e.home, ".kogen")
	if err := os.MkdirAll(kogenDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kogenDir, "private-words.txt"), []byte(word+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	existing := "-----BEGIN " + "RSA PRIVATE KEY-----\n/Users/alice/old\n10.0.0.1\n" + word + "\n"
	e.write("legacy.txt", existing)
	e.run("git", "add", "legacy.txt")
	e.run("git", "commit", "-qm", "preexisting legacy file")
	e.approve()
	f := e.prov
	f.then(f.calls(
		"write_file", map[string]any{"path": "app.txt", "content": "candidate\n/Users/example/ok\n/home/user/ok\n"},
	))
	start := e.head()
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("exit %d\n%s", a.exit, a.shown())
	}
	if e.head() == start {
		t.Fatal("expected a new commit")
	}
}

func TestBuildAllowsOnlyHomeFoldersTheRepositoryHolds(t *testing.T) {
	t.Parallel()
	linux := func(name string) string { return "/home/" + name + "/jobs" }
	macos := func(name string) string { return "/Users/" + name + "/jobs" }
	windows := func(name string) string { return `C:\Users\` + name + `\jobs` }
	cases := []struct {
		name      string
		committed map[string]string
		words     string
		writes    map[string]string
		refused   []string
	}{
		{name: "edited line naming a held folder", committed: map[string]string{"job.txt": "run " + linux("builder") + " daily\n"}, writes: map[string]string{"job.txt": "run " + linux("builder") + " hourly\n"}},
		{name: "new file naming a held folder", committed: map[string]string{"job.txt": linux("builder") + "\n"}, writes: map[string]string{"new.txt": linux("builder") + "/other\n"}},
		{name: "held name in another case and system", committed: map[string]string{"job.txt": windows("Builder") + "\n"}, writes: map[string]string{"new.txt": macos("BUILDER") + "\n"}},
		{name: "other names than the held one", committed: map[string]string{"job.txt": linux("builder") + "\n"}, writes: map[string]string{"a.txt": linux("builder2") + "\n", "b.txt": linux("builder") + " " + linux("other") + "\n"}, refused: []string{"a.txt:1", "b.txt:1"}},
		{name: "same new path in two files", writes: map[string]string{"a.txt": linux("builder") + "\n", "b.txt": linux("builder") + "\n"}, refused: []string{"a.txt:1", "b.txt:1"}},
		{name: "name held only in a binary file", committed: map[string]string{"blob.bin": "\x00\n" + linux("builder") + "\n"}, writes: map[string]string{"a.txt": linux("builder") + "\n"}, refused: []string{"a.txt:1"}},
		{name: "held name that is a private word", committed: map[string]string{"job.txt": linux("builder") + "\n"}, words: "builder\n", writes: map[string]string{"a.txt": linux("builder") + "\n"}, refused: []string{"a.txt:1: private word"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			if tc.words != "" {
				if err := os.MkdirAll(filepath.Join(e.home, ".kogen"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(e.home, ".kogen", "private-words.txt"), []byte(tc.words), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for name, content := range tc.committed {
				e.write(name, content)
				e.run("git", "add", name)
			}
			if len(tc.committed) > 0 {
				e.run("git", "commit", "-qm", "committed home folders")
				e.approve()
			}
			writes := []any{"write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}}
			for name, content := range tc.writes {
				writes = append(writes, "write_file", map[string]any{"path": name, "content": content})
			}
			e.prov.then(e.prov.calls(writes...))
			for range 8 {
				e.prov.then(e.prov.calls("finish", map[string]any{"summary": "done"}))
			}
			start := e.head()
			a := e.build()
			if len(tc.refused) == 0 {
				if a.exit != 0 || e.head() == start {
					t.Fatalf("got exit %d and no commit, want a commit\n%s", a.exit, a.shown())
				}
				return
			}
			eq(t, "exit", a.exit, 1)
			eq(t, "head", e.head(), start)
			for _, where := range tc.refused {
				contains(t, "stdout", a.out.String(), where)
			}
			lacks(t, "stdout", a.out.String(), linux("builder"))
		})
	}
}
