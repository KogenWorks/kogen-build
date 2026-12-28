# Let a build repair a failing setup

Slug: let-a-build-repair-a-failing-setup
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### let-a-build-repair-a-failing-setup

### Problem

A Build runs `commands.setup` before its builder starts, and a failing command ends it as `environment/setup_failed`. When the failure is on main itself, such as a tool download that a locked version can no longer make, the request that repairs it cannot run either, so someone has to commit the repair to main by hand.

### Need

Fetch branch `lab/repair-setup-2` (one commit on d01f4ff7, root tree `cb95d36f48921805bcb408ab3aebdf05ca923627`) and apply its changes to the working tree, uncommitted, with `git diff --binary d01f4ff7 FETCH_HEAD | git apply`; write nothing else. Lab experiment `build-repairs-setup-20261228` records its runs. The commit:

- reads one standalone line of the Intent, outside code blocks: `This change repairs setup: <reason>.`;
- with that line, lets a Build whose setup fails at the start go on: the builder works on the tree as it is, gets the failing command and its output in its brief, and no check baseline is taken;
- runs the whole setup on the candidate, in the checkout and then in the clean copy the checks run in; while a command fails in the checkout, no fixer, check, acceptance or one-time proof runs, and while one fails in the clean copy only, no check or one-time proof runs; either way the failure goes back to the builder as an unmet item;
- ends the Build as `candidate/setup_still_fails`, naming the command, only when the builder stops with one still failing (no progress or round limit);
- without that line, stops as before, and the `next:` line of the refusal also names the line;
- moves the code-block and comment skipping of the retirement sentences into `proseLines`, which both readers use;
- documents this in the README and adds `build/setuprepair_test.go`.

It changes these 8 files: `README.md`, and under `build/`: `build.go`, `builder.go`, `core_state.go`, `goal.go`, `history.go`, `setuprepair.go`, `setuprepair_test.go`.

Unchanged: a Build whose setup passes, with or without the line; the retirement sentences; `go.mod` and `go.sum`. Earlier Intents are history; the unit tests stay green.

### Acceptance

Each fails on main and passes after, run from the repository root.

- With the line, a builder that reads first and repairs over two edits lands (native and external), one that stops with setup failing is refused, and passing setup builds as usual. On main the Build stops at startup with exit 3:

```sh
( f=build/zz_acceptance_test.go; cat > $f <<'EOF'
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

func TestAcceptanceSetupRepair(t *testing.T) {
	for _, tc := range []struct {
		setup, last string
		external    bool
		exit        int
	}{{"grep -q two app.txt", "two\n", false, 0}, {"grep -q two app.txt", "two\n", true, 0}, {"grep -q two app.txt", "one\n", false, 1}, {"true", "two\n", false, 0}} {
		e := newEnv(t, func(c *project.Config) { c.Setup = []string{tc.setup} })
		e.write(project.IntentMDPath(testSlug), e.read(project.IntentMDPath(testSlug))+"\nThis change repairs setup: a download fails.\n")
		e.approve()
		var with []func(*Input)
		if tc.external {
			e.useExecutor("")
			with = append(with, withExecutor(newFakeExecutor(t, func(n int, _ context.Context, root string, _ executor.Input) (executor.RoundResult, error) {
				var err error
				if n > 1 {
					err = os.WriteFile(filepath.Join(root, "app.txt"), []byte(map[bool]string{true: "one\n", false: tc.last}[n == 2]), 0o644)
				}
				return executor.RoundResult{Ending: executor.EndFinish}, err
			}), nil))
		}
		write := func(c string) handler { return e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": c}) }
		turns := []handler{e.prov.calls("read_file", map[string]any{"path": "app.txt"}), write("one\n"), write(tc.last)}
		if tc.setup == "true" {
			turns = turns[2:]
		}
		e.prov.then(append(turns, sayings(8)...)...)
		a := e.build(with...)
		if a.exit != tc.exit || (tc.exit == 1) != strings.Contains(a.out.String(), "candidate/setup_still_fails") {
			t.Errorf("%+v: exit %d\n%s", tc, a.exit, a.out)
		}
	}
}
EOF
go test ./build -run '^TestAcceptanceSetupRepair$' -count=1; s=$?; rm $f; exit $s )
```

- Without the line, the refusal names the line. On main it does not:

```sh
( f=build/zz_acceptance_test.go; cat > $f <<'EOF'
package build

import (
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestAcceptanceSetupMessage(t *testing.T) {
	e := newEnv(t, func(c *project.Config) { c.Setup = []string{"exit 4"} })
	a := e.build()
	if a.exit != 3 || !strings.Contains(a.out.String(), "This change repairs setup: <reason>.") {
		t.Errorf("exit %d\n%s", a.exit, a.out)
	}
}
EOF
go test ./build -run '^TestAcceptanceSetupMessage$' -count=1; s=$?; rm $f; exit $s )
```
