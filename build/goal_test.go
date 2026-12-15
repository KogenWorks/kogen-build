package build

import (
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-verification/verify"
)

func TestGoalRequiresEveryCheckGreen(t *testing.T) {
	t.Parallel()
	green := verify.Pass{Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "go-test"}}}
	if got := goalFailures(green); got != nil {
		t.Fatalf("green pass: %v", got)
	}
	for name, pass := range map[string]verify.Pass{
		"not green":     {Clean: true},
		"check failed":  {Clean: true, Green: true, Checks: []verify.CommandResult{{Name: "go-test", Status: 1}}},
		"check not run": {Clean: true, Green: true, NotRun: []string{"vet"}},
		"tree moved":    {Clean: true, Green: true, Moved: []string{"a"}},
		"unclean":       {Green: true},
	} {
		if got := goalFailures(pass); len(got) == 0 {
			t.Errorf("%s: no unmet items", name)
		}
	}
	got := goalFailures(verify.Pass{Clean: true, NotRun: []string{"vet"}, Checks: []verify.CommandResult{{Name: "go-test", Command: "go test", Status: 1}}})
	if len(got) != 2 || !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "check not run: vet") }) {
		t.Fatalf("all unmet results go back together: %v", got)
	}
}
