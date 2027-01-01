const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');
const { After, Given, Then, When } = require('@cucumber/cucumber');

const execFileAsync = promisify(execFile);

function state(world) {
  if (!world.buildPromoteQuintToSpecQuint) {
    world.buildPromoteQuintToSpecQuint = {
      dir: fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-promote-quint-')),
      result: null,
    };
  }
  return world.buildPromoteQuintToSpecQuint;
}

After(function () {
  const s = this.buildPromoteQuintToSpecQuint;
  if (s && s.dir && typeof s.dir === 'string') {
    fs.rmSync(s.dir, { recursive: true, force: true });
  }
  delete this.buildPromoteQuintToSpecQuint;
});

function buildGoTestSource(testName, imports, helpers, body) {
  const importLines = imports.map((imp) => `\t"${imp}"`).join('\n');
  return `package build

import (
${importLines}
)
${helpers}
func ${testName}(t *testing.T) {
${body}
}
`;
}

const PROMOTE_HELPER = `
func setupPromoteAttempt(t *testing.T, root, slug, approved string) *Attempt {
	t.Helper()
	modelRel := project.ModelPath(slug)
	intentRel := project.IntentMDPath(slug)
	configRel := ".kogen/project.yaml"
	intentText := "# Test\\n\\nSlug: " + slug + "\\nModel: " + modelRel + " invariants=Safe seed=1 samples=10 steps=5\\nAcceptance:\\n"
	configText := "version: 1\\ncommands:\\n  setup: []\\n  fix: []\\n  checks: []\\n"
	files := map[string]string{
		modelRel:  approved,
		intentRel: intentText,
		configRel: configText,
	}
	for rel, content := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := project.LoadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := project.Baseline(root, slug, cfg)
	if err != nil {
		t.Fatal(err)
	}
	digests := map[string]string{}
	for _, rel := range baseline {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		digests[rel] = hex.EncodeToString(sum[:])
	}
	err = project.WriteApproval(root, project.Approval{
		Slug:       slug,
		SHA256:     project.Hash(root, baseline),
		Base:       "0000000000000000000000000000000000000000",
		Approver:   "test",
		ApprovedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	approvalBytes, err := os.ReadFile(project.ApprovalPath(root, slug))
	if err != nil {
		t.Fatal(err)
	}
	return &Attempt{
		State: State{
			Root:            root,
			Slug:            slug,
			Baseline:        baseline,
			BaselineDigests: digests,
			ApprovalBytes:   base64.StdEncoding.EncodeToString(approvalBytes),
			Config:          cfg,
		},
		intent: &project.Intent{
			Slug:  slug,
			Model: &project.ModelSpec{Path: modelRel, Invariants: []string{"Safe"}, Seed: "1", Samples: "10", Steps: "5"},
		},
	}
}
`;

async function runOverlayTest(world, testName, imports, helpers, body) {
  const s = state(world);
  const testFile = path.join(s.dir, 'promote_quint_probe_test.go');
  const overlayFile = path.join(s.dir, 'overlay.json');
  const repoRoot = process.cwd();
  const virtualTarget = path.join(repoRoot, 'build', 'promote_quint_probe_test.go');
  fs.writeFileSync(testFile, buildGoTestSource(testName, imports, helpers, body), 'utf8');
  fs.writeFileSync(overlayFile, JSON.stringify({ Replace: { [virtualTarget]: testFile } }), 'utf8');
  try {
    const { stdout, stderr } = await execFileAsync(
      'go',
      ['test', '-v', '-count=1', `-overlay=${overlayFile}`, '-run', `^${testName}$`, './build'],
      { cwd: repoRoot, maxBuffer: 4 * 1024 * 1024 }
    );
    const out = stdout + stderr;
    assert.ok(out.includes(`--- PASS: ${testName}`), `expected ${testName} to pass, got:\n${out}`);
    s.result = { ok: true, out };
  } catch (err) {
    const out = (err.stdout || '') + (err.stderr || '') + (err.message || '');
    s.result = { ok: false, out };
  }
}

Given('build-promote-quint-to-spec-quint: a repository with living model {string} and approved Intent {string} declaring module {string}', function (livingPath, slug, mod) {
  const s = state(this);
  s.livingPath = livingPath;
  s.slug = slug;
  s.mod = mod;
});

When('build-promote-quint-to-spec-quint: promoteModel runs for {string}', async function (slug) {
  const s = state(this);
  if (s.livingPath) {
    const imports = [
      'crypto/sha256',
      'encoding/base64',
      'encoding/hex',
      'os',
      'path/filepath',
      'testing',
      'github.com/KogenAI/kogen-coordinator/project',
    ];
    const body = `
	root := t.TempDir()
	living := filepath.Join(root, ${JSON.stringify(s.livingPath)})
	if err := os.MkdirAll(filepath.Dir(living), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(living, []byte("module ${s.mod} { val Old = true }\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	approved := "module ${s.mod} { val Safe = true }\\n"
	b := setupPromoteAttempt(t, root, ${JSON.stringify(slug)}, approved)
	if err := b.promoteModel(); err != nil {
		t.Fatalf("promoteModel failed: %v", err)
	}
	got, err := os.ReadFile(living)
	if err != nil {
		t.Fatalf("read living model: %v", err)
	}
	if string(got) != approved {
		t.Fatalf("living model got %q, want %q", string(got), approved)
	}
	if _, err := os.Stat(filepath.Join(root, ".kogen/models")); !os.IsNotExist(err) {
		t.Fatalf("expected no .kogen/models directory, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "spec/quint/model.json")); !os.IsNotExist(err) {
		t.Fatalf("expected no spec/quint/model.json, got err=%v", err)
	}
`;
    await runOverlayTest(this, 'TestBuildPromoteQuintUpdateInPlace', imports, PROMOTE_HELPER, body);
    return;
  }

  const imports = [
    'crypto/sha256',
    'encoding/base64',
    'encoding/hex',
    'os',
    'path/filepath',
    'strings',
    'testing',
    'github.com/KogenAI/kogen-coordinator/project',
  ];
  const body = `
	root := t.TempDir()
	approved := "module ${s.mod} { val Safe = true }\\n"
	b := setupPromoteAttempt(t, root, ${JSON.stringify(slug)}, approved)
	if err := b.promoteModel(); err != nil {
		t.Fatalf("promoteModel failed: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "spec/quint"))
	if err != nil {
		t.Fatalf("expected spec/quint directory: %v", err)
	}
	var qnt []string
	for _, entry := range entries {
		if entry.Name() == "model.json" {
			t.Fatalf("unexpected model.json in spec/quint/")
		}
		if strings.HasSuffix(entry.Name(), ".qnt") {
			qnt = append(qnt, entry.Name())
		}
	}
	if len(qnt) != 1 {
		t.Fatalf("expected 1 .qnt file under spec/quint/, got %v", qnt)
	}
	got, err := os.ReadFile(filepath.Join(root, "spec/quint", qnt[0]))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != approved {
		t.Fatalf("promoted model got %q, want %q", string(got), approved)
	}
	if _, err := os.Stat(filepath.Join(root, ".kogen/models")); !os.IsNotExist(err) {
		t.Fatalf("expected no .kogen/models directory, got err=%v", err)
	}
`;
  await runOverlayTest(this, 'TestBuildPromoteQuintNewModel', imports, PROMOTE_HELPER, body);
});

Then('build-promote-quint-to-spec-quint: {string} contains the approved model bytes and no {string} or {string} exists', function (_livingPath, _modelsDir, _manifest) {
  const s = state(this);
  assert.ok(s.result && s.result.ok, s.result ? s.result.out : 'no result recorded');
});

Given('build-promote-quint-to-spec-quint: a repository with no {string} directory and approved Intent {string} declaring module {string}', function (_dir, slug, mod) {
  const s = state(this);
  s.livingPath = '';
  s.slug = slug;
  s.mod = mod;
});

Then('build-promote-quint-to-spec-quint: exactly one {string} file exists under {string} with the approved model bytes and no {string} or {string} exists', function (_ext, _dir, _modelsDir, _manifest) {
  const s = state(this);
  assert.ok(s.result && s.result.ok, s.result ? s.result.out : 'no result recorded');
});

Given('build-promote-quint-to-spec-quint: a repository with living models {string} and {string}, a non-qnt file {string}, and a legacy {string}', function (first, second, readme, legacy) {
  const s = state(this);
  s.first = first;
  s.second = second;
  s.readme = readme;
  s.legacy = legacy;
});

When('build-promote-quint-to-spec-quint: maintainedModels runs on the repository', async function () {
  const s = state(this);
  const imports = [
    'os',
    'path/filepath',
    'reflect',
    'strings',
    'testing',
    'github.com/KogenAI/kogen-loop/sys',
  ];
  const body = `
	root := t.TempDir()
	files := map[string]string{
		${JSON.stringify(s.first)}: "module alpha { val Safe = true }\\n",
		${JSON.stringify(s.second)}: "module beta { val Good = true }\\n",
		${JSON.stringify(s.readme)}: "# Quint\\n",
		${JSON.stringify(s.legacy)}: "{\\"path\\":\\".kogen/models/old/model.qnt\\"}",
		".kogen/models/old/model.qnt": "module old { val Old = true }\\n",
	}
	for rel, content := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	specs, err := maintainedModels(root)
	if err != nil {
		t.Fatalf("maintainedModels failed: %v", err)
	}
	var got []string
	for _, spec := range specs {
		got = append(got, spec.Path)
	}
	want := []string{${JSON.stringify(s.first)}, ${JSON.stringify(s.second)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("maintainedModels got %v, want %v", got, want)
	}
	badRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(badRoot, "spec/quint/bad.qnt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := maintainedModels(badRoot); err == nil {
		t.Fatalf("expected error for non-regular spec/quint/bad.qnt")
	} else if e, ok := sys.AsError(err); !ok || e.Class != "candidate" || !strings.Contains(e.Detail, "spec/quint/bad.qnt") {
		t.Fatalf("expected candidate error naming spec/quint/bad.qnt, got %v", err)
	}
`;
  await runOverlayTest(this, 'TestBuildPromoteQuintMaintainedModels', imports, '', body);
});

Then('build-promote-quint-to-spec-quint: it returns only {string} and {string} and refuses a non-regular {string} directory', function (_first, _second, _bad) {
  const s = state(this);
  assert.ok(s.result && s.result.ok, s.result ? s.result.out : 'no result recorded');
});

Given('build-promote-quint-to-spec-quint: a repository with living model {string} and draft model {string}', function (livingPath, draftPath) {
  const s = state(this);
  s.livingPath = livingPath;
  s.draftPath = draftPath;
});

When('build-promote-quint-to-spec-quint: brief runs for {string}', async function (slug) {
  const s = state(this);
  const imports = [
    'os',
    'path/filepath',
    'strings',
    'testing',
    'github.com/KogenAI/kogen-coordinator/project',
  ];
  const body = `
	root := t.TempDir()
	living := filepath.Join(root, ${JSON.stringify(s.livingPath)})
	if err := os.MkdirAll(filepath.Dir(living), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(living, []byte("module billing { val Living = true }\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	draft := filepath.Join(root, ${JSON.stringify(s.draftPath)})
	if err := os.MkdirAll(filepath.Dir(draft), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(draft, []byte("module billing { val Draft = true }\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	featurePath := filepath.Join(root, project.FeaturePath(${JSON.stringify(slug)}))
	if err := os.MkdirAll(filepath.Dir(featurePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(featurePath, []byte("Feature: Billing\\n  Scenario: Ok\\n    Then it works\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &Attempt{
		State: State{
			Root:   root,
			Slug:   ${JSON.stringify(slug)},
			Config: &project.Config{},
		},
		intent: &project.Intent{
			Title: "Update billing",
			Slug:  ${JSON.stringify(slug)},
			Text:  "# Update billing\\n",
			Model: &project.ModelSpec{Path: ${JSON.stringify(s.draftPath)}, Invariants: []string{"Living"}},
		},
	}
	br, err := b.brief()
	if err != nil {
		t.Fatalf("brief failed: %v", err)
	}
	if !strings.Contains(br.Stable, "val Living = true") {
		t.Fatalf("expected brief to contain living model, got:\\n%s", br.Stable)
	}
	if strings.Contains(br.Stable, "val Draft = true") {
		t.Fatalf("expected brief not to contain draft model, got:\\n%s", br.Stable)
	}
`;
  await runOverlayTest(this, 'TestBuildPromoteQuintBrief', imports, '', body);
});

Then('build-promote-quint-to-spec-quint: the brief contains the living model content and not the draft model content', function () {
  const s = state(this);
  assert.ok(s.result && s.result.ok, s.result ? s.result.out : 'no result recorded');
});
