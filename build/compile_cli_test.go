package build

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-build/cmd"
)

func compileCLI(t *testing.T) string {
	t.Helper()
	if _, err := cmd.Sources.ReadFile("kogen-build/main.go"); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "kogen-build")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/kogen-build").CombinedOutput(); err != nil {
		t.Fatalf("compile CLI: %v %s", err, out)
	}
	return bin
}
