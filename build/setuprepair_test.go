package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestSetupRepair(t *testing.T) {
	t.Parallel()
	const line = "This change repairs setup: the tool download is broken."
	const broken = "grep -q candidate app.txt || { echo setup-broke; exit 4; }"
	for _, tc := range []struct {
		name, setup, line, write string
		exit, requests, commits  int
		stdout                   []string
	}{
		{"the line lands the repair", broken, line, "candidate\n", 0, 1, 1,
			[]string{"setup fails before any edit and the Intent repairs setup: Setup setup-1 failed (status=4).", "landed fixture"}},
		{"without the line the Build stops", broken, "", "candidate\n", 3, 0, 0,
			[]string{"environment/setup_failed: Setup setup-1 failed (status=4).\n  setup-broke\n",
				"; to repair setup through a request instead, give it the standalone line `This change repairs setup: <reason>.`"}},
		{"a quoted line is not the line", broken, "```\n" + line + "\n```", "candidate\n", 3, 0, 0, []string{"environment/setup_failed"}},
		{"a candidate whose setup still fails is refused", broken, line, "other\n", 1, 1, 0,
			[]string{"candidate/setup_still_fails: this setup command still fails on the candidate, so nothing was committed: commands.setup[0]: " + broken}},
		{"setup that passes builds as usual", "true", line, "candidate\n", 0, 1, 1, []string{"landed fixture"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			trace := filepath.Join(t.TempDir(), "trace")
			e := newEnv(t, func(c *project.Config) {
				c.Setup = []string{tc.setup}
				c.Fix = []string{"echo fix $(cat app.txt) >> " + trace}
				c.Checks = []project.Check{{Name: "check", Run: "echo check $(cat app.txt) >> " + trace}}
			})
			if tc.line != "" {
				e.write(project.IntentMDPath(testSlug), e.read(project.IntentMDPath(testSlug))+"\n"+tc.line+"\n")
				e.approve()
			}
			e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": tc.write}))
			start := e.head()
			a := e.build()
			eq(t, "exit", a.exit, tc.exit)
			for _, want := range tc.stdout {
				contains(t, "stdout", a.out.String(), want)
			}
			eq(t, "requests", e.prov.count(), tc.requests)
			eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), []string{"0", "1"}[tc.commits])
			ran, _ := os.ReadFile(trace)
			repairing := tc.setup == broken && tc.requests > 0
			eq(t, "check before any edit", strings.HasPrefix(string(ran), "check baseline\n"), tc.requests > 0 && !repairing)
			if tc.exit == 1 {
				eq(t, "fixers and checks on a candidate whose setup fails", string(ran), "")
			}
			if repairing {
				eq(t, "brief", strings.Contains(jsonText(e.prov.requests()[0]["input"]), "# Setup fails on the unchanged tree"), true)
			}
		})
	}
}
