package build

import (
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestBuildPromptsAreTrimmedAndKeepCoreRules(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		text     string
		oldBytes int
		required []string
	}{
		{
			name:     "builder",
			text:     BuilderInstructions(),
			oldBytes: 5696,
			required: []string{"shell", "read_file", "write_file", "replace_text", "finish", "report_blocker", "protected baseline", "shared test support", "Do not commit"},
		},
		{
			name:     "goal-builder",
			text:     promptFile("goal-builder"),
			oldBytes: 6156,
			required: []string{"shell", "read_file", "write_file", "replace_text", "report_blocker", "earlier Intents", "cannot be changed", "protected baseline", "shared test support", "Do not commit"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.text) >= tc.oldBytes {
				t.Fatalf("got %d bytes, want less than %d", len(tc.text), tc.oldBytes)
			}
			for _, part := range tc.required {
				if !strings.Contains(tc.text, part) {
					t.Errorf("got prompt missing %q", part)
				}
			}
		})
	}
}

func TestPrepareContextAppliesClearLateDuringRepairs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	run, err := StartRun(e.root)
	if err != nil {
		t.Fatal(err)
	}
	approval := encodeBase64([]byte(`{"sha256":"` + strings.Repeat("a", 64) + `"}`))
	repo := e.gitRepo()
	chunk := strings.Repeat("a", 150000)
	input := []any{
		map[string]any{"role": "user", "content": "opening intent"},
		map[string]any{"type": "function_call", "call_id": "c1", "name": "shell", "arguments": "{}"},
		map[string]any{"type": "function_call_output", "call_id": "c1", "output": chunk},
		map[string]any{"type": "function_call", "call_id": "c2", "name": "shell", "arguments": "{}"},
		map[string]any{"type": "function_call_output", "call_id": "c2", "output": "ok"},
	}
	toolDefs := []any{map[string]any{"type": "function", "name": "shell", "parameters": map[string]any{"type": "object"}}}

	earlyAttempt := &Attempt{
		State: State{
			Root: e.root, Start: e.head(), Excluded: []string{}, Repairs: 0, Run: run, ApprovalBytes: approval,
			Config: &project.Config{}, Continuation: Continuation{Stage: StageBuilder, Input: input}, WorkingContext: map[string]*OwnerContext{},
		},
		deps: e.deps(), repo: repo, s: sessionOf(e),
	}
	gotEarly, err := earlyAttempt.prepareContext("build", defaultRole(), "policy", input, toolDefs)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotEarly) != len(input) {
		t.Fatalf("got %d items before repairs, want %d untrimmed", len(gotEarly), len(input))
	}

	lateAttempt := &Attempt{
		State: State{
			Root: e.root, Start: e.head(), Excluded: []string{}, Repairs: 1, Run: run, ApprovalBytes: approval,
			Config: &project.Config{}, Continuation: Continuation{Stage: StageBuilder, Input: input}, WorkingContext: map[string]*OwnerContext{},
		},
		deps: e.deps(), repo: repo, s: sessionOf(e),
	}
	m, err := measure(lateAttempt.bodyOf(defaultRole(), "policy", input, toolDefs, "build"), defaultRole())
	if err != nil {
		t.Fatal(err)
	}
	if !m.Fits || m.RenderedBytes <= m.InputBudgetBytes/4 || m.RenderedBytes > m.InputBudgetBytes/2 {
		t.Fatalf("got fixture bytes %d for budget %d, want between 1/4 and 1/2", m.RenderedBytes, m.InputBudgetBytes)
	}
	gotLate, err := lateAttempt.prepareContext("build", defaultRole(), "policy", input, toolDefs)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotLate) >= len(input) {
		t.Fatalf("got %d items during repairs, want fewer than %d after clearlate", len(gotLate), len(input))
	}
	foundReset := false
	for _, it := range gotLate {
		if msg, ok := it.(map[string]any); ok {
			if s, ok := msg["content"].(string); ok && strings.HasPrefix(s, resetMarker) {
				foundReset = true
			}
		}
	}
	if !foundReset {
		t.Fatalf("got no %q message after clearlate reset", strings.TrimSpace(resetMarker))
	}
}
