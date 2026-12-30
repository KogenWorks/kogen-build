package build

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSuitePathDoesNotExposeSystemErl(t *testing.T) {
	resolved, err := exec.LookPath("erl")
	if !pathHasTool(systemPath, "erl") {
		if err == nil {
			t.Fatalf("got erl at %q, want not found", resolved)
		}
		return
	}
	if err != nil {
		t.Fatalf("got LookPath(erl) error %v, want stub on PATH", err)
	}
	for _, dir := range filepath.SplitList(systemPath) {
		if filepath.Clean(filepath.Dir(resolved)) == filepath.Clean(dir) {
			t.Fatalf("got erl at %q inside system directory %q, want suite stub", resolved, dir)
		}
	}
	cmd := exec.Command(resolved, "-noshell", "-eval", "halt().")
	out, runErr := cmd.CombinedOutput()
	var ee *exec.ExitError
	if !errors.As(runErr, &ee) || ee.ExitCode() != 1 || len(out) != 0 {
		t.Fatalf("got erl exit err=%v output=%q, want exit 1 with empty output", runErr, string(out))
	}
}

func TestWriteErlStub(t *testing.T) {
	cases := []struct {
		name     string
		withErl  bool
		wantStub bool
	}{
		{name: "system has erl", withErl: true, wantStub: true},
		{name: "system lacks erl", withErl: false, wantStub: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			sysDir := t.TempDir()
			marker := filepath.Join(t.TempDir(), "started")
			if tc.withErl {
				script := "#!/bin/sh\necho started > '" + strings.ReplaceAll(marker, "'", `'\''`) + "'\n"
				if err := os.WriteFile(filepath.Join(sysDir, "erl"), []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := writeErlStub(bin, sysDir); err != nil {
				t.Fatalf("got writeErlStub error %v, want nil", err)
			}
			stub := filepath.Join(bin, "erl")
			st, err := os.Stat(stub)
			if !tc.wantStub {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("got stat(%q) err=%v, want not exist", stub, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("got stat(%q) err=%v, want stub file", stub, err)
			}
			if st.Mode()&0o111 == 0 {
				t.Fatalf("got stub mode %v, want executable", st.Mode())
			}
			var ee *exec.ExitError
			if err := exec.Command(stub, "-noshell", "-eval", "halt().").Run(); !errors.As(err, &ee) || ee.ExitCode() != 1 {
				t.Fatalf("got stub err=%v, want exit 1", err)
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("got marker stat err=%v, want system erl never started", err)
			}
		})
	}
}
