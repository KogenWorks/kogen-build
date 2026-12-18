package build

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// The native builder stops on no tool-call repeats of a red verification pass (noprogress.go),
// never on repeated tool calls: four identical continuing reads followed by an edit complete.
func TestNativeBuilderRepeatedCallsContinue(t *testing.T) {
	t.Parallel()
	raw, _ := json.Marshal(project.Role{Model: "gpt-6.1-sol", Effort: "medium"})
	if string(raw) != `{"Provider":"","Model":"gpt-6.1-sol","Effort":"medium"}` {
		t.Fatalf("default role JSON %s", raw)
	}
	e := newEnv(t, func(c *project.Config) { c.Checks = []project.Check{{Name: "done", Run: "test -f done.txt"}} })
	e.scopeIntent("done")
	e.approve()
	script := []handler{}
	for i := 0; i < 4; i++ {
		script = append(script, e.prov.calls("read_file", map[string]any{"path": "a"}))
	}
	e.prov.then(append(script, e.prov.calls("write_file", map[string]any{"path": "done.txt", "content": "done\n"}))...)
	if a := e.build(); a.exit != 0 || e.prov.count() != 5 {
		t.Fatalf("exit %d %d\n%s", a.exit, e.prov.count(), a.shown())
	}
	id := e.onlyRun()
	data, err := os.ReadFile(e.runPath(id, "checkpoint.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(data)), "noprogress") {
		t.Fatalf("checkpoint retains a fingerprint option: %s", data)
	}
	log, err := os.ReadFile(e.runPath(id, "log.jsonl"))
	if err != nil || strings.Contains(string(log), "native_no") {
		t.Fatalf("log %s %v", log, err)
	}
}
