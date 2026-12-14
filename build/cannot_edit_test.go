package build

import (
	"strings"
	"testing"
)

func TestCannotEditStopsBuildImmediatelyWithReason(t *testing.T) {
	e := newEnv(t)
	e.committing(map[string]string{"large.txt": "content\n"})
	f := e.prov
	f.then(f.calls("cannot_edit", map[string]any{
		"paths":  []any{"large.txt"},
		"reason": "file exceeds read window and cannot be rewritten safely",
	}))
	a := e.build()
	if a.exit != 1 {
		t.Fatalf("expected exit 1, got %d\n%s", a.exit, a.shown())
	}
	shown := a.shown()
	if !strings.Contains(shown, "build_blocked") || !strings.Contains(shown, "BUILDER-CANNOT-EDIT") || !strings.Contains(shown, "large.txt") || !strings.Contains(shown, "file exceeds read window") {
		t.Fatalf("unexpected output:\n%s", shown)
	}
}

func TestInvalidCannotEditReturnsFeedbackAndAllowsFinish(t *testing.T) {
	e := newEnv(t)
	e.committing(map[string]string{"app.txt": "before\n"})
	f := e.prov
	f.then(
		f.calls("cannot_edit", map[string]any{"reason": "   "}),
		f.calls("write_file", map[string]any{"path": "app.txt", "content": "after\n"}, "finish", map[string]any{"summary": "done"}),
		submit(f, "approve"),
	)
	a := e.build()
	if a.exit != 0 {
		t.Fatalf("expected exit 0, got %d\n%s", a.exit, a.shown())
	}
	eq(t, "file", e.read("app.txt"), "after\n")
}
