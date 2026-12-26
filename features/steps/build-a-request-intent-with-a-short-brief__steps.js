const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const WORLD_KEY = 'build-a-request-intent-with-a-short-brief';
const DRIVER_SRC = path.join('features', 'steps', 'build-a-request-intent-with-a-short-brief__driver', 'main.go');

function ensureDriver(state) {
  if (state.driverBin && fs.existsSync(state.driverBin)) {
    return state.driverBin;
  }
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-req-intent-bin-'));
  state.tempDirs.push(dir);
  const bin = path.join(dir, 'driver');
  execFileSync('go', ['build', '-o', bin, path.resolve(DRIVER_SRC)], {
    cwd: process.cwd(),
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  state.driverBin = bin;
  return bin;
}

function runDriver(state, mode) {
  const bin = ensureDriver(state);
  const out = execFileSync(bin, [mode], {
    cwd: process.cwd(),
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  return JSON.parse(out);
}

function headingsOutsideFence(text) {
  let fence = '';
  const outside = new Set();
  for (const line of text.split('\n')) {
    if (fence) {
      if (line.startsWith(fence) && line.replace(/`/g, '') === '') {
        fence = '';
      }
      continue;
    }
    if (line.startsWith('```')) {
      const m = line.match(/^`+/);
      fence = m ? m[0] : '```';
      continue;
    }
    outside.add(line);
  }
  return outside;
}

After(function () {
  const state = this[WORLD_KEY];
  if (!state || typeof state !== 'object' || !Array.isArray(state.tempDirs)) {
    return;
  }
  for (const d of state.tempDirs) {
    try {
      fs.rmSync(d, { recursive: true, force: true });
    } catch (_) {
      // ignore cleanup error
    }
  }
  delete this[WORLD_KEY];
});

Given('build-a-request-intent-with-a-short-brief: a driver environment is prepared', function () {
  this[WORLD_KEY] = { tempDirs: [] };
});

When(
  'build-a-request-intent-with-a-short-brief: the Build runs for a request Intent without acceptance.feature that quotes a design reference, a failing one-time proof, and triple-backtick code',
  { timeout: 60000 },
  function () {
    const state = this[WORLD_KEY];
    state.requestBuild = runDriver(state, 'request-build');
  }
);

Then('build-a-request-intent-with-a-short-brief: the Build succeeds and commits the candidate', function () {
  const r = this[WORLD_KEY].requestBuild;
  assert.equal(r.exit, 0, `expected exit 0, got ${r.exit}; err=${r.err}; output=${r.output}`);
  assert.equal(r.err, '', `expected empty error, got ${r.err}`);
  assert.equal(r.committed_app.trim(), 'candidate', `expected committed app.txt to be candidate, got ${JSON.stringify(r.committed_app)}`);
});

Then('build-a-request-intent-with-a-short-brief: package facts record package_state as valid', function () {
  const r = this[WORLD_KEY].requestBuild;
  assert.equal(r.package_state, 'valid', `expected package_state valid, got ${JSON.stringify(r.package_state)}`);
});

Then(
  'build-a-request-intent-with-a-short-brief: the builder opening request has one non-empty text block without README, testing rules, source provenance, acceptance feature, file list, or screen script lines',
  function () {
    const r = this[WORLD_KEY].requestBuild;
    assert.ok(Array.isArray(r.opening_blocks), 'opening_blocks must be an array');
    assert.equal(r.opening_blocks.length, 1, `expected exactly 1 text block (no empty dynamic block), got ${r.opening_blocks.length}`);
    const body = r.opening_blocks[0];
    assert.ok(body.trim().length > 0, 'opening block must be non-empty');
    for (const forbidden of [
      'unique-readme-marker',
      '# Project instructions (README.md)',
      '# Testing rules',
      'Source provenance:',
      '# Acceptance feature',
      '# Files',
      'scripts/screen',
      '# Looking at the screen',
    ]) {
      assert.ok(!body.includes(forbidden), `lean request brief must not contain ${JSON.stringify(forbidden)}`);
    }
  }
);

Then(
  'build-a-request-intent-with-a-short-brief: the builder opening request widens the Intent fence so configured commands, protected paths, and working rules stay outside any code fence',
  function () {
    const body = this[WORLD_KEY].requestBuild.opening_blocks[0];
    assert.ok(body.includes('````markdown\n'), 'expected 4-backtick markdown fence past embedded triple backticks');
    const outside = headingsOutsideFence(body);
    for (const heading of ['# Configured commands', '# Protected paths (never edit)', '# Working rules']) {
      assert.ok(outside.has(heading), `heading ${JSON.stringify(heading)} was swallowed inside an open code fence`);
    }
  }
);

Then(
  'build-a-request-intent-with-a-short-brief: the builder opening request includes configured commands, protected paths, working rules, and the required notices',
  function () {
    const body = this[WORLD_KEY].requestBuild.opening_blocks[0];
    for (const want of [
      '# Intent: Update app',
      '# Configured commands',
      'gate: test -f app.txt',
      '# Protected paths (never edit)',
      '# Working rules',
      'Never add a comment or annotation that silences a check',
      'Shared test support is not edited unless the Intent names it',
      'Files in another Intent',
    ]) {
      assert.ok(body.includes(want), `lean request brief missing ${JSON.stringify(want)}`);
    }
  }
);

Then('build-a-request-intent-with-a-short-brief: the native builder system prompt is unchanged', function () {
  const expected = fs.readFileSync(path.join(process.cwd(), 'build', 'prompts', 'goal-builder.md'), 'utf8').trim();
  const got = (this[WORLD_KEY].requestBuild.instructions || '').trim();
  assert.equal(got, expected, 'native builder system prompt must match build/prompts/goal-builder.md');
});

When(
  'build-a-request-intent-with-a-short-brief: the Build runs for a request Intent whose builder stalls before repairing',
  { timeout: 60000 },
  function () {
    const state = this[WORLD_KEY];
    state.recovery = runDriver(state, 'recovery');
  }
);

Then(
  'build-a-request-intent-with-a-short-brief: the recovery conversation receives the Intent, configured commands, protected paths, and working rules',
  function () {
    const r = this[WORLD_KEY].recovery;
    assert.equal(r.exit, 0, `expected exit 0, got ${r.exit}; err=${r.err}; output=${r.output}`);
    assert.ok(Array.isArray(r.recovery_requests) && r.recovery_requests.length >= 1, `expected at least 1 recovery request, got ${JSON.stringify(r.recovery_requests)}`);
    const rec = r.recovery_requests[0];
    for (const want of ['# Intent: Update app', '# Configured commands', '# Protected paths (never edit)', '# Working rules']) {
      assert.ok(rec.includes(want), `recovery request missing ${JSON.stringify(want)}`);
    }
  }
);

When(
  'build-a-request-intent-with-a-short-brief: the Build runs for both a marked request Intent and a standard Intent with a Request heading',
  { timeout: 60000 },
  function () {
    const state = this[WORLD_KEY];
    state.markedBuild = runDriver(state, 'request-build');
    state.standardBuild = runDriver(state, 'standard-build');
  }
);

Then('build-a-request-intent-with-a-short-brief: the marked request Intent builds with the lean single-block brief', function () {
  const r = this[WORLD_KEY].markedBuild;
  assert.equal(r.exit, 0, `marked request Intent failed: exit=${r.exit} err=${r.err} output=${r.output}`);
  assert.equal(r.opening_blocks.length, 1, `expected 1 block for marked request Intent, got ${r.opening_blocks.length}`);
});

Then(
  'build-a-request-intent-with-a-short-brief: the standard Intent builds with the full two-block brief including README, testing rules, source provenance, acceptance feature, and file list',
  function () {
    const r = this[WORLD_KEY].standardBuild;
    assert.equal(r.exit, 0, `standard Intent failed: exit=${r.exit} err=${r.err} output=${r.output}`);
    assert.equal(r.opening_blocks.length, 2, `expected 2 blocks for standard Intent, got ${r.opening_blocks.length}`);
    const [stable, dynamic] = r.opening_blocks;
    for (const want of [
      '# Acceptance feature',
      '# Project instructions (README.md)',
      'unique-readme-marker',
      '# Testing rules (docs/testing-rules.md)',
      'Source provenance:',
    ]) {
      assert.ok(stable.includes(want), `standard Intent stable block missing ${JSON.stringify(want)}`);
    }
    assert.ok(dynamic.includes('# Files\n\n'), `standard Intent dynamic block missing # Files`);
  }
);

Given('build-a-request-intent-with-a-short-brief: the repository go.mod file is readable', function () {
  const goModPath = path.join(process.cwd(), 'go.mod');
  assert.ok(fs.existsSync(goModPath), 'go.mod must exist');
  this[WORLD_KEY] = { tempDirs: [], goModPath };
});

When('build-a-request-intent-with-a-short-brief: go.mod is inspected for prerequisite module pins', function () {
  const state = this[WORLD_KEY];
  state.goMod = fs.readFileSync(state.goModPath, 'utf8');
});

Then(
  'build-a-request-intent-with-a-short-brief: go.mod pins kogen-verification at f40ef2070e1e, kogen-executor at c8650ee652c8, and kogen-review at 7fc199ba3f0f',
  function () {
    const goMod = this[WORLD_KEY].goMod;
    for (const [mod, rev] of [
      ['github.com/KogenAI/kogen-verification', 'f40ef2070e1e'],
      ['github.com/KogenAI/kogen-executor', 'c8650ee652c8'],
      ['github.com/KogenAI/kogen-review', '7fc199ba3f0f'],
    ]) {
      const re = new RegExp(`${mod.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s+v[^\\s]+-${rev}\\b`);
      assert.match(goMod, re, `go.mod must pin ${mod} at ${rev}`);
    }
  }
);
