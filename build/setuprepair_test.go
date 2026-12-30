package build

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
)

const (
	repairLine   = "This change repairs setup: the tool download is broken."
	brokenSetup  = "grep -q one a.txt 2>/dev/null && grep -q candidate app.txt || { echo setup-broke; exit 4; }"
	stillFailing = "candidate/setup_still_fails: this setup command still fails on the candidate, so nothing was committed: commands.setup[0]: " + brokenSetup
)

func repairEnv(t *testing.T, setup, line string) (*env, string) {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	e := newEnv(t, func(c *project.Config) {
		c.Setup = []string{setup}
		c.Fix = []string{"echo fix $(cat app.txt) >> " + trace}
		c.Checks = []project.Check{{Name: "check", Run: "echo check $(cat app.txt) >> " + trace}}
	})
	if line != "" {
		e.write(project.IntentMDPath(testSlug), e.read(project.IntentMDPath(testSlug))+"\n"+line+"\n")
		e.approve()
	}
	return e, trace
}

func TestSetupRepairAtStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, setup, line string
		exit, requests    int
		stdout            []string
	}{
		{"without the line the Build stops", brokenSetup, "", 3, 0,
			[]string{"environment/setup_failed: Setup setup-1 failed (status=4).\n  setup-broke\n",
				"; to repair setup through a request instead, give it the standalone line `This change repairs setup: <reason>.`"}},
		{"a quoted line is not the line", brokenSetup, "```\n" + repairLine + "\n```", 3, 0, []string{"environment/setup_failed"}},
		{"setup that passes builds as usual", "true", repairLine, 0, 1, []string{"landed fixture"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e, trace := repairEnv(t, tc.setup, tc.line)
			e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
			a := e.build()
			eq(t, "exit", a.exit, tc.exit)
			for _, want := range tc.stdout {
				contains(t, "stdout", a.out.String(), want)
			}
			eq(t, "requests", e.prov.count(), tc.requests)
			ran, _ := os.ReadFile(trace)
			eq(t, "check before any edit", strings.HasPrefix(string(ran), "check baseline\n"), tc.requests > 0)
		})
	}
}

func TestSetupRepairByTheNativeBuilder(t *testing.T) {
	t.Parallel()
	for _, repairs := range []bool{true, false} {
		t.Run(map[bool]string{true: "reads, then repairs over two edits", false: "stops with setup still failing"}[repairs], func(t *testing.T) {
			t.Parallel()
			e, trace := repairEnv(t, brokenSetup, repairLine)
			write := func(path, content string) handler {
				return e.prov.calls("write_file", map[string]any{"path": path, "content": content})
			}
			turns := []handler{e.prov.calls("read_file", map[string]any{"path": "app.txt"}), write("a.txt", "one\n")}
			if repairs {
				turns = append(turns, write("app.txt", "candidate\n"))
			} else {
				turns = append(turns, sayings(8)...)
			}
			e.prov.then(turns...)
			start := e.head()
			a := e.build()
			ran, _ := os.ReadFile(trace)
			contains(t, "brief", jsonText(e.prov.requests()[0]["input"]), "# Setup fails on the unchanged tree")
			contains(t, "feedback", jsonText(e.prov.requests()[1]["input"]), "failed setup setup-1")
			if !repairs {
				if a.exit != 1 {
					t.Fatalf("exit %d after %d requests\n%s\n%s", a.exit, e.prov.count(), a.shown(), a.errs)
				}
				contains(t, "stdout", a.out.String(), stillFailing)
				contains(t, "stdout", a.out.String(), "the builder stopped as no_progress")
				eq(t, "head", e.head(), start)
				eq(t, "fixers and checks", string(ran), "")
				return
			}
			eq(t, "exit", a.exit, 0)
			eq(t, "requests", e.prov.count(), 3)
			eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
			eq(t, "first run of fixers and checks", strings.HasPrefix(string(ran), "fix candidate\ncheck candidate\n"), true)
		})
	}
}

func TestSetupRepairByAnExternalBuilder(t *testing.T) {
	t.Parallel()
	for _, name := range []string{executor.ClaudeCode, executor.Antigravity} {
		for _, repairs := range []bool{true, false} {
			t.Run(name+map[bool]string{true: " reads, then repairs over two rounds", false: " stops with setup still failing"}[repairs], func(t *testing.T) {
				t.Parallel()
				e, trace := repairEnv(t, brokenSetup, repairLine)
				e.setRole("build", "  build:\n    executor: "+name+"\n    model: claude-sonnet-5-5\n    effort: high\n")
				e.run("git", "commit", "-qm", "build with "+name)
				e.approve()
				f := newFakeExecutor(t, func(n int, ctx context.Context, root string, in executor.Input) (executor.RoundResult, error) {
					files := map[int]string{2: "a.txt", 3: "app.txt"}
					path, content := files[n], map[int]string{2: "one\n", 3: "candidate\n"}[n]
					if !repairs && n > 2 {
						path, content = "a.txt", "one\n"
					}
					if path != "" {
						if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o644); err != nil {
							return executor.RoundResult{}, err
						}
					}
					return executor.RoundResult{Ending: executor.EndFinish, Handle: executor.Handle{Executor: name, SessionID: "fake-session-1", Resume: executor.ResumeNone}}, nil
				})
				f.desc.Name = name
				start := e.head()
				a := e.build(withExecutor(f, nil))
				ran, _ := os.ReadFile(trace)
				in := f.seen()
				if len(in) < 3 {
					t.Fatalf("%d rounds\n%s", len(in), a.shown())
				}
				contains(t, "feedback", in[1].Feedback, "setup-broke")
				if !repairs {
					eq(t, "exit", a.exit, 1)
					contains(t, "stdout", a.out.String(), stillFailing)
					eq(t, "head", e.head(), start)
					eq(t, "fixers and checks", string(ran), "")
					return
				}
				eq(t, "exit", a.exit, 0)
				eq(t, "rounds", len(in), 3)
				eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
				eq(t, "first run of fixers and checks", strings.HasPrefix(string(ran), "fix candidate\ncheck candidate\n"), true)
			})
		}
	}
}

func TestSetupRepairWhereTheCheckoutAndTheScratchTreeDisagree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, setup, ran string }{
		{"fails in the checkout only", "test ! -d .kogen/local/runs || { echo setup-broke; exit 4; }", ""},
		{"fails in the scratch tree only", "grep -q candidate app.txt && test -d .kogen/local/runs || { echo setup-broke; exit 4; }", "fix candidate\n"},
	} {
		for _, name := range []string{executor.Native, executor.ClaudeCode} {
			t.Run(tc.name+" "+name, func(t *testing.T) {
				t.Parallel()
				e, trace := repairEnv(t, tc.setup, repairLine)
				e.write(project.IntentMDPath(testSlug), e.read(project.IntentMDPath(testSlug))+"\n## One-time proofs\n- proof: `echo proof >> "+trace+"`\n")
				e.approve()
				var with []func(*Input)
				if name == executor.Native {
					e.prov.then(append([]handler{e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"})}, sayings(8)...)...)
				} else {
					e.setRole("build", "  build:\n    executor: "+name+"\n    model: claude-sonnet-5-5\n    effort: high\n")
					e.run("git", "commit", "-qm", "build with "+name)
					e.approve()
					f := newFakeExecutor(t, func(n int, _ context.Context, root string, _ executor.Input) (executor.RoundResult, error) {
						var err error
						if n == 1 {
							err = os.WriteFile(filepath.Join(root, "app.txt"), []byte("candidate\n"), 0o644)
						}
						return executor.RoundResult{Ending: executor.EndFinish, Handle: executor.Handle{Executor: name, SessionID: "fake-session-1", Resume: executor.ResumeNone}}, err
					})
					f.desc.Name = name
					with = append(with, withExecutor(f, nil))
				}
				start := e.head()
				a := e.build(with...)
				ran, _ := os.ReadFile(trace)
				eq(t, "exit", a.exit, 1)
				contains(t, "stdout", a.out.String(), "candidate/setup_still_fails")
				eq(t, "head", e.head(), start)
				eq(t, "no check or one-time proof", strings.ReplaceAll(string(ran), tc.ran, ""), "")
				eq(t, "fixers", strings.Contains(string(ran), "fix"), tc.ran != "")
			})
		}
	}
}

func TestSetupRepairIgnoresGitIgnoredFiles(t *testing.T) {
	t.Parallel()
	const ignoredSetup = "test -f ignored.flag && grep -q candidate app.txt || { echo setup-missing-flag; exit 4; }"
	t.Run("ignored file alone does not land", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{executor.Native, executor.ClaudeCode} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				e, trace := repairEnv(t, ignoredSetup, repairLine)
				e.write(".gitignore", e.read(".gitignore")+"\nignored.flag\n")
				e.run("git", "add", ".gitignore")
				e.run("git", "commit", "-qm", "ignore flag")
				e.approve()
				var with []func(*Input)
				if name == executor.Native {
					e.prov.then(append([]handler{
						e.prov.calls("write_file", map[string]any{"path": "ignored.flag", "content": "ok\n"}),
						e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}),
					}, sayings(8)...)...)
				} else {
					e.setRole("build", "  build:\n    executor: "+name+"\n    model: claude-sonnet-5-5\n    effort: high\n")
					e.run("git", "commit", "-qm", "build with "+name)
					e.approve()
					f := newFakeExecutor(t, func(n int, _ context.Context, root string, _ executor.Input) (executor.RoundResult, error) {
						if n == 1 {
							if err := os.WriteFile(filepath.Join(root, "ignored.flag"), []byte("ok\n"), 0o644); err != nil {
								return executor.RoundResult{}, err
							}
							if err := os.WriteFile(filepath.Join(root, "app.txt"), []byte("candidate\n"), 0o644); err != nil {
								return executor.RoundResult{}, err
							}
						}
						return executor.RoundResult{Ending: executor.EndFinish, Handle: executor.Handle{Executor: name, SessionID: "fake-session-1", Resume: executor.ResumeNone}}, nil
					})
					f.desc.Name = name
					with = append(with, withExecutor(f, nil))
				}
				start := e.head()
				a := e.build(with...)
				ran, _ := os.ReadFile(trace)
				eq(t, "exit", a.exit, 1)
				contains(t, "stdout", a.out.String(), "candidate/setup_still_fails")
				contains(t, "stdout", a.out.String(), "setup-missing-flag")
				eq(t, "head", e.head(), start)
				eq(t, "no check ran", strings.Contains(string(ran), "check"), false)
			})
		}
	})
	t.Run("committed repair after ignored file lands", func(t *testing.T) {
		t.Parallel()
		const repairableSetup = "test -f committed.flag || test -f ignored.flag || { echo setup-missing-flag; exit 4; }"
		e, _ := repairEnv(t, repairableSetup, repairLine)
		e.write(".gitignore", e.read(".gitignore")+"\nignored.flag\n")
		e.run("git", "add", ".gitignore")
		e.run("git", "commit", "-qm", "ignore flag")
		e.approve()
		e.prov.then(
			e.prov.calls("write_file", map[string]any{"path": "ignored.flag", "content": "ok\n"}),
			e.prov.calls("write_file", map[string]any{"path": "committed.flag", "content": "ok\n"}),
		)
		start := e.head()
		a := e.build()
		eq(t, "exit", a.exit, 0)
		contains(t, "feedback", jsonText(e.prov.requests()[1]["input"]), "setup-missing-flag")
		eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
	})
	t.Run("passing setup with ignored file behaves as before", func(t *testing.T) {
		t.Parallel()
		const seededSetup = "test -f ignored.flag || { echo setup-missing-flag; exit 4; }"
		e, _ := repairEnv(t, seededSetup, "")
		e.write(".gitignore", e.read(".gitignore")+"\nignored.flag\n")
		e.run("git", "add", ".gitignore")
		e.run("git", "commit", "-qm", "ignore flag")
		e.write("ignored.flag", "ok\n")
		e.approve()
		e.prov.then(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
		start := e.head()
		a := e.build()
		eq(t, "exit", a.exit, 0)
		eq(t, "commits", e.gitOut("rev-list", "--count", start+"..HEAD"), "1")
	})
}
