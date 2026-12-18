package build

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

const (
	projectYAML = ".kogen/project.yaml"
	modelsYAML  = ".kogen/models.yaml"
)

// roleEntryRe finds the entry of role under the root models: key of a models file: its `  role:`
// line and the indented lines that follow.
func roleEntryRe(role string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(role) + `:.*\n(    .*\n)*`)
}

// setRole makes entry, the role's lines as they stand under the root models: key of a models
// file (`  build:\n    model: m\n    effort: high\n` or `  build: {provider: anthropic, model: m,
// effort: high}\n`), the role's lineup in the project, and stages the file it wrote. It writes
// `.kogen/models.yaml`, starting it as `models:\n` when absent, replacing the role's entry if the
// file has one and keeping the other roles. It never writes project.yaml.
func (e *env) setRole(role, entry string) {
	e.t.Helper()
	text := "models:\n"
	if b, err := os.ReadFile(filepath.Join(e.root, modelsYAML)); err == nil {
		text = string(b)
	} else if !errors.Is(err, os.ErrNotExist) {
		e.t.Fatal(err)
	}
	if re := roleEntryRe(role); re.MatchString(text) {
		text = re.ReplaceAllLiteralString(text, entry)
	} else {
		text += entry
	}
	e.write(modelsYAML, text)
	e.run("git", "add", modelsYAML)
}

// loadLineup loads a configuration whose lineup is the roles in models, written as they stand
// under the root models: key of `.kogen/models.yaml` (`  build: {model: m, effort: low}\n`).
// Roles it omits keep project.DefaultModels().
func loadLineup(t *testing.T, models string) *project.Config {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, projectYAML), "version: 1\n", 0o644)
	writeFile(t, filepath.Join(root, modelsYAML), "models:\n"+models, 0o644)
	cfg, err := project.LoadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// lineupFileForms are the forms in which the Build's prompts name the protected files: the
// coordinator lists `.kogen/models.yaml` right after `.kogen/project.yaml`, as a sentence list or
// as list items (also inside JSON text, where the newline is written `\n` or `\\n`).
var lineupFileForms = [][2]string{
	{", .kogen/project.yaml.", ", .kogen/project.yaml, .kogen/models.yaml."},
	{"- .kogen/project.yaml\n", "- .kogen/project.yaml\n- .kogen/models.yaml\n"},
	{`- .kogen/project.yaml\n`, `- .kogen/project.yaml\n- .kogen/models.yaml\n`},
	{`- .kogen/project.yaml\\n`, `- .kogen/project.yaml\\n- .kogen/models.yaml\\n`},
}

// trackedLineupFileForms are the forms of the sorted list of the project's files in a prompt, in
// which a project that holds `.kogen/models.yaml` lists it between `.gitignore` and
// `.kogen/project.yaml`.
var trackedLineupFileForms = [][2]string{
	{".gitignore\n.kogen/project.yaml\n", ".gitignore\n.kogen/models.yaml\n.kogen/project.yaml\n"},
	{`.gitignore\n.kogen/project.yaml\n`, `.gitignore\n.kogen/models.yaml\n.kogen/project.yaml\n`},
	{`.gitignore\\n.kogen/project.yaml\\n`, `.gitignore\\n.kogen/models.yaml\\n.kogen/project.yaml\\n`},
}

// localLineupEnv is a fixture project with a valid per-machine lineup: the default roles in
// `.kogen/local/models.yaml`, uncommitted and Git-ignored like every `.kogen/local` file.
func redUntilOK(c *project.Config) {
	c.Checks = []project.Check{{Name: "ok", Run: "test -f ok.txt"}}
}

func localLineupEnv(t *testing.T, mutate ...func(*project.Config)) (*env, string) {
	t.Helper()
	e := newEnv(t, mutate...)
	valid := project.ModelsTemplate()
	e.write(project.LocalModelsPath, valid)
	return e, valid
}

// TestLocalLineupChangedAfterCheckpointRefusedOnResume: a Build whose per-machine lineup
// changes after its checkpoint is refused on resume with candidate/baseline_changed naming
// the path; nothing is committed and no verification pass completes.
func TestLocalLineupChangedAfterCheckpointRefusedOnResume(t *testing.T) {
	t.Parallel()
	e, _ := localLineupEnv(t, redUntilOK)
	e.scopeIntent("ok")
	e.approve()
	f := e.prov
	start := e.head()
	opened := make(chan struct{})
	f.then(f.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
	f.then(hang(opened))
	a, done := e.start()
	select {
	case <-opened:
	case <-done:
		t.Fatalf("the Build ended before the checkpoint: exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	a.s.Interrupt("SIGINT")
	<-done
	id := e.onlyRun()
	e.write(project.LocalModelsPath, e.read(project.LocalModelsPath)+"# edited after the checkpoint\n")
	f.replace(f.calls("write_file", map[string]any{"path": "ok.txt", "content": "ok\n"}))
	r := e.resume(id)
	if r.exit != 1 || !strings.Contains(r.shown(), "candidate/baseline_changed") || !strings.Contains(r.shown(), project.LocalModelsPath) {
		t.Fatalf("the changed per-machine lineup was not refused: exit %d err %v\n%s", r.exit, r.err, r.shown())
	}
	if e.gitOut("rev-list", "--count", start+"..HEAD") != "0" {
		t.Fatal("the refused Build committed")
	}
	var resumed string
	for _, other := range e.runIDs() {
		if other != id {
			resumed = other
		}
	}
	if passes := eventsNamed(e.events(resumed), "pass"); len(passes) != 0 {
		t.Fatalf("a verification pass completed after the lineup changed: %v", passes)
	}
	eq(t, "outcome", e.result(resumed)["outcome"], any("baseline_changed"))
}

// TestUnchangedLocalLineupLands: a valid per-machine lineup the Build never changes lets the
// Build land exactly as without one.
func TestUnchangedLocalLineupLands(t *testing.T) {
	t.Parallel()
	e, valid := localLineupEnv(t)
	start := e.head()
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	if e.gitOut("rev-list", "--count", start+"..HEAD") != "1" {
		t.Fatal("not exactly one commit")
	}
	if e.read("app.txt") != "candidate\n" || e.gitOut("show", "HEAD:app.txt") != "candidate" {
		t.Fatal("the candidate is not committed")
	}
	if e.read(project.LocalModelsPath) != valid {
		t.Fatal("the Build changed the per-machine lineup")
	}
}

// TestTeamLineupEditDoesNotSurvive: with a per-machine lineup present, the team lineup keeps
// its protected-file behavior: a Build shell edit of `.kogen/models.yaml` is restored and does
// not survive the Build.
func TestTeamLineupEditDoesNotSurvive(t *testing.T) {
	t.Parallel()
	e, _ := localLineupEnv(t)
	e.trackLineup()
	start := e.head()
	e.prov.then(e.prov.calls("shell", map[string]any{"command": "printf '# edited by the Build\\n' >> " + project.ModelsPath}))
	a := e.build()
	if a.exit != 0 || a.err != nil {
		t.Fatalf("exit %d err %v\n%s", a.exit, a.err, a.shown())
	}
	if e.gitOut("rev-list", "--count", start+"..HEAD") != "1" {
		t.Fatal("not exactly one commit")
	}
	team := e.read(project.ModelsPath)
	if strings.TrimSpace(team) != e.gitOut("show", "HEAD:"+project.ModelsPath) || strings.Contains(team, "edited by the Build") {
		t.Fatalf("the team lineup kept the Build's edit: %q", team)
	}
}
