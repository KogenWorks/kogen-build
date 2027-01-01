package build

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestSuccessiveModelIntentsKeepIndependentSpecifications(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	original := e.read(project.IntentMDPath(testSlug))
	model := "module fixture { val Safe = true }\n"
	e.write(project.ModelPath(testSlug), model)
	e.write(project.IntentMDPath(testSlug), strings.Replace(original, "not applicable — no model for this fixture", project.ModelPath(testSlug)+" invariants=Safe,Other seed=007 samples=03 steps=04", 1))
	e.approve()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(e.aux, "models.trace")
	tool := filepath.Join(e.aux, "quint.js")
	writeFile(t, tool, `const fs=require('fs');fs.appendFileSync(process.env.MODEL_TRACE,JSON.stringify(process.argv.slice(2))+'\n');`, 0644)
	e.extraEnv = append(e.extraEnv, "MODEL_TRACE="+trace)
	run := func(slug string) {
		e.prov.then(landScript(e.prov)...)
		a := e.build(func(in *Input) { in.Slug = slug; in.Deps.Tools = verify.Tools{Node: node, Quint: tool} })
		if a.exit != 0 {
			t.Fatalf("%s: %s", slug, a.shown())
		}
	}
	run(testSlug)
	if e.read("spec/quint/fixture.qnt") != model || e.read(project.ModelPath(testSlug)) != model {
		t.Fatal("model bytes changed")
	}
	if _, err := os.Stat(filepath.Join(e.root, ".kogen/models")); !os.IsNotExist(err) {
		t.Fatalf("unexpected .kogen/models: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.root, "spec/quint/model.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected spec/quint/model.json: %v", err)
	}
	slug := "later"
	laterModel := "module later { val Good = true }\n"
	e.write(project.ModelPath(slug), laterModel)
	md := strings.ReplaceAll(original, "fixture", slug)
	e.write(project.IntentMDPath(slug), strings.Replace(md, "not applicable — no model for this later", project.ModelPath(slug)+" invariants=Good seed=9 samples=5 steps=6", 1))
	e.write(project.FeaturePath(slug), testFeature)
	green := filepath.Join(e.aux, "later.ndjson")
	writeFile(t, green, reportFor(t, project.FeaturePath(slug), testFeature, "PASSED"), 0644)
	// accept.sh is a link to the read-only script every fixture shares: replace it, never write through it.
	if err := os.Remove(filepath.Join(e.aux, "accept.sh")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(e.aux, "accept.sh"), "#!/bin/sh\ncp '"+green+"' \"$KOGEN_ACCEPTANCE_REPORT\"\n", 0755)
	cfg, err := project.LoadConfig(e.root)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := project.Baseline(e.root, slug, cfg)
	if err != nil {
		t.Fatal(err)
	}
	err = project.WriteApproval(e.root, project.Approval{Slug: slug, SHA256: project.Hash(e.root, baseline), Base: e.head(), Approver: "Kogen Integration <kogen-integration@example.invalid>", ApprovedAt: "2026-10-22T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(trace, nil, 0644); err != nil {
		t.Fatal(err)
	}
	run(slug)
	if e.read("spec/quint/fixture.qnt") != model || e.read("spec/quint/later.qnt") != laterModel {
		t.Fatal("maintained models changed")
	}
	specs, err := maintainedModels(e.root)
	if err != nil {
		t.Fatal(err)
	}
	want := []project.ModelSpec{{Path: "spec/quint/fixture.qnt"}, {Path: "spec/quint/later.qnt"}}
	if !reflect.DeepEqual(specs, want) {
		t.Fatalf("specs: %#v", specs)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var args []string
		if err = json.Unmarshal([]byte(line), &args); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, args)
	}
	for _, m := range want {
		expected := []string{"typecheck", m.Path}
		found := false
		for _, call := range calls {
			if reflect.DeepEqual(call, expected) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %v in %v", expected, calls)
		}
	}
	for _, p := range []string{"spec/quint/fixture.qnt", "spec/quint/later.qnt"} {
		e.gitOut("show", "HEAD:"+p)
	}
	if _, err := os.Stat(filepath.Join(e.root, ".kogen/models")); !os.IsNotExist(err) {
		t.Fatalf("unexpected .kogen/models: %v", err)
	}
}

func TestModelFreeBuildDoesNotCreateModelStorage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.prov.then(landScript(e.prov)...)
	a := e.build()
	if a.exit != 0 {
		t.Fatal(a.shown())
	}
	if _, err := os.Stat(filepath.Join(e.root, ".kogen/models")); !os.IsNotExist(err) {
		t.Fatalf("model storage: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.root, "spec/quint")); !os.IsNotExist(err) {
		t.Fatalf("spec/quint storage: %v", err)
	}
}

func TestResumeVerifiesMaintainedModel(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	modelPath := "spec/quint/earlier.qnt"
	e.write(modelPath, "module earlier { val Safe = true }\n")
	e.run("git", "add", "spec/quint")
	e.run("git", "commit", "-qm", "maintained model")
	e.approve()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(e.aux, "resume.trace")
	tool := filepath.Join(e.aux, "resume.js")
	writeFile(t, tool, `const fs=require('fs');fs.appendFileSync(process.env.MODEL_TRACE,JSON.stringify(process.argv.slice(2))+'\n');`, 0644)
	e.extraEnv = append(e.extraEnv, "MODEL_TRACE="+trace)
	id, _ := e.interruptedAtRequest(e.prov.calls("write_file", map[string]any{"path": "app.txt", "content": "candidate\n"}))
	e.prov.replace(e.prov.calls("finish", map[string]any{"summary": "done"}))
	a := e.resume(id, func(in *ResumeInput) { in.Deps.Tools = verify.Tools{Node: node, Quint: tool} })
	if a.exit != 0 {
		t.Fatal(a.shown())
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `["typecheck","spec/quint/earlier.qnt"]`) {
		t.Fatalf("resume trace: %s", data)
	}
}

func TestPromoteEmptyDirectoryUsesApprovedModel(t *testing.T) {
	for _, refined := range []bool{false, true} {
		t.Run(map[bool]string{false: "empty", true: "refined"}[refined], func(t *testing.T) {
			e := newEnv(t)
			source := "module fixture { val Safe = true }\n"
			if refined {
				e.write(".kogen/local/archive/model.qnt", "old archived model\n")
				source = "module fixture { val Safe = true val Other = true }\n"
			}
			original := e.read(project.IntentMDPath(testSlug))
			e.write(project.ModelPath(testSlug), source)
			e.write(project.IntentMDPath(testSlug), strings.Replace(original, "not applicable — no model for this fixture", project.ModelPath(testSlug)+" invariants=Safe seed=7 samples=3 steps=4", 1))
			e.approve()
			node, err := exec.LookPath("node")
			if err != nil {
				t.Fatal(err)
			}
			tool := filepath.Join(e.aux, "quint.js")
			writeFile(t, tool, "", 0644)
			e.prov.then(landScript(e.prov)...)
			a := e.build(func(in *Input) { in.Deps.Tools = verify.Tools{Node: node, Quint: tool} })
			if a.exit != 0 {
				t.Fatalf("%s err=%v stderr=%s", a.shown(), a.err, a.errs.String())
			}
			if got := e.read("spec/quint/fixture.qnt"); got != source {
				t.Fatalf("model: %q", got)
			}
			if _, err := os.Stat(filepath.Join(e.root, ".kogen/models")); !os.IsNotExist(err) {
				t.Fatalf("unexpected .kogen/models: %v", err)
			}
			if _, err := os.Stat(filepath.Join(e.root, "spec/quint/model.json")); !os.IsNotExist(err) {
				t.Fatalf("unexpected spec/quint/model.json: %v", err)
			}
		})
	}
}

func TestPromoteEmptyApprovedSourceRefused(t *testing.T) {
	e := newEnv(t)
	original := e.read(project.IntentMDPath(testSlug))
	e.write(project.ModelPath(testSlug), "")
	e.write(project.IntentMDPath(testSlug), strings.Replace(original, "not applicable — no model for this fixture", project.ModelPath(testSlug)+" invariants=Safe seed=7 samples=3 steps=4", 1))
	e.approve()
	dir := filepath.Join(e.root, "spec/quint")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(e.aux, "quint.js")
	writeFile(t, tool, "", 0644)
	e.prov.then(landScript(e.prov)...)
	a := e.build(func(in *Input) { in.Deps.Tools = verify.Tools{Node: node, Quint: tool} })
	if a.exit == 0 || !strings.Contains(a.shown()+a.errs.String(), "model directory") {
		t.Fatalf("expected promotion refusal: %s %v %s", a.shown(), a.err, a.errs.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("model directory changed: %v, %v", entries, err)
	}
}

func TestMaintainedModelsDiscovery(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if specs, err := maintainedModels(root); err != nil || specs != nil {
		t.Fatalf("absent models root: %#v, %v", specs, err)
	}
	dir := filepath.Join(root, "spec/quint")
	writeFile(t, filepath.Join(dir, "README.md"), "# Quint\n", 0644)
	writeFile(t, filepath.Join(dir, "alpha.qnt"), "module alpha { val Safe = true }\n", 0644)
	writeFile(t, filepath.Join(dir, "beta.qnt"), "module beta { val Good = true }\n", 0644)
	writeFile(t, filepath.Join(root, ".kogen/models/old/model.json"), `{"path":".kogen/models/old/model.qnt"}`, 0644)
	writeFile(t, filepath.Join(root, ".kogen/models/old/model.qnt"), "module old { val Old = true }\n", 0644)
	specs, err := maintainedModels(root)
	if err != nil {
		t.Fatalf("maintainedModels: %v", err)
	}
	want := []project.ModelSpec{{Path: "spec/quint/alpha.qnt"}, {Path: "spec/quint/beta.qnt"}}
	if !reflect.DeepEqual(specs, want) {
		t.Fatalf("specs got %#v, want %#v", specs, want)
	}
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, root string)
		want  string
	}{
		{
			name: "directory_source",
			setup: func(t *testing.T, root string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Join(root, "spec/quint/bad.qnt"), 0755); err != nil {
					t.Fatal(err)
				}
			},
			want: "spec/quint/bad.qnt",
		},
		{
			name: "symlink_source",
			setup: func(t *testing.T, root string) {
				t.Helper()
				target := filepath.Join(root, "outside.qnt")
				writeFile(t, target, "module outside {}\n", 0644)
				dir := filepath.Join(root, "spec/quint")
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(dir, "link.qnt")); err != nil {
					t.Fatal(err)
				}
			},
			want: "spec/quint/link.qnt",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			tc.setup(t, root)
			_, err := maintainedModels(root)
			e, ok := sys.AsError(err)
			if !ok || e.Class != "candidate" || e.Exit != 1 || !strings.Contains(e.Detail, tc.want) {
				t.Fatalf("wanted candidate refusal naming %s, got %v", tc.want, err)
			}
		})
	}
}
