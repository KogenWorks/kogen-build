package consumes

import (
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/silencing"
)

// Compile-time pins of the silencing API kogen-build uses.
var (
	_ func(string) ([]silencing.Permission, []silencing.Mistake)                   = silencing.Permissions
	_ func(*git.Repo, string, string, silencing.Options) (silencing.Result, error) = silencing.Compare
	_ silencing.Options                                                            = silencing.Options{Exclude: []string{}, Permissions: []silencing.Permission{}}
	_ []silencing.Rise                                                             = silencing.Result{}.Rises
	_ []silencing.ConfigChange                                                     = silencing.Result{}.Configs
	_ []silencing.FileRise                                                         = silencing.Rise{}.Files
	_ string                                                                       = silencing.FileRise{}.Path
	_ []silencing.Marker                                                           = silencing.FileRise{}.Markers
	_ int                                                                          = silencing.Marker{}.Line
	_ string                                                                       = silencing.Marker{}.Rule + silencing.Marker{}.Text
	_ string                                                                       = silencing.ConfigChange{}.Path
)

func TestSilencingPermissionsAndMistakes(t *testing.T) {
	text := "This change silences SampleRule in lib/a.ex: contract requires this order.\n" +
		"This change edits the lint configuration .credo.exs: skip sample fixtures.\n" +
		"This change silences BadLine\n"
	perms, mistakes := silencing.Permissions(text)
	if len(perms) != 2 {
		t.Fatalf("got %d permissions (%+v), want 2", len(perms), perms)
	}
	if perms[0].Rule != "SampleRule" || perms[0].Path != "lib/a.ex" {
		t.Fatalf("got first perm %+v, want SampleRule in lib/a.ex", perms[0])
	}
	if perms[1].Rule != "" || perms[1].Path != ".credo.exs" {
		t.Fatalf("got second perm %+v, want config edit for .credo.exs", perms[1])
	}
	if len(mistakes) != 1 {
		t.Fatalf("got %d mistakes (%+v), want 1", len(mistakes), mistakes)
	}
}

func TestSilencingCompare(t *testing.T) {
	fx := newRepo(t)
	fx.write(t, ".credo.exs", "%{configs: [%{name: \"default\"}]}\n")
	fx.git(t, "add", ".credo.exs")
	fx.git(t, "commit", "-qm", "seed credo")
	start := fx.head(t)
	repo := git.New(fx.Dir, nil)

	fx.write(t, "lib/a.ex", "defmodule A do\n  # credo:disable-for-next-line Sample.Check.SampleRule\n  def f, do: :ok\nend\n")
	fx.write(t, "protected/p.ex", "defmodule P do\n  # credo:disable-for-next-line Sample.Check.SampleRule\n  def p, do: :ok\nend\n")
	fx.write(t, ".credo.exs", "%{configs: [%{name: \"default\", files: %{excluded: []}}]}\n")
	fx.git(t, "add", ".")
	fx.git(t, "commit", "-qm", "add silencing and edit config")
	after := fx.head(t)

	res, err := silencing.Compare(repo, start, after, silencing.Options{Exclude: []string{"protected/p.ex"}})
	check(t, err)
	if len(res.Rises) != 1 || len(res.Rises[0].Files) != 1 || res.Rises[0].Files[0].Path != "lib/a.ex" {
		t.Fatalf("got rises %+v, want single rise in lib/a.ex", res.Rises)
	}
	m := res.Rises[0].Files[0].Markers[0]
	if m.Line != 2 || m.Rule != "SampleRule" || m.Text == "" {
		t.Fatalf("got marker %+v, want line 2 SampleRule", m)
	}
	if len(res.Configs) != 1 || res.Configs[0].Path != ".credo.exs" {
		t.Fatalf("got configs %+v, want .credo.exs", res.Configs)
	}

	perms, _ := silencing.Permissions(
		"This change silences SampleRule in lib/a.ex: allowed.\n" +
			"This change edits the lint configuration .credo.exs: allowed.\n",
	)
	allowed, err := silencing.Compare(repo, start, after, silencing.Options{
		Exclude:     []string{"protected/p.ex"},
		Permissions: perms,
	})
	check(t, err)
	if len(allowed.Rises) != 0 || len(allowed.Configs) != 0 {
		t.Fatalf("got %+v with permissions, want empty result", allowed)
	}
}
