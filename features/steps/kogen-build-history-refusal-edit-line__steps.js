const { When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const KEY = 'kogen-build-history-refusal-edit-line';

function getState(world) {
  if (!world[KEY] || typeof world[KEY] !== 'object' || Array.isArray(world[KEY])) {
    world[KEY] = {};
  }
  return world[KEY];
}

function runOverlayTest(world, testName) {
  const state = getState(world);
  const root = process.cwd();
  const tmpDir = state.tmpDir || fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-editline-'));
  state.tmpDir = tmpDir;
  const driver = path.join(root, 'features', 'steps', 'kogen-build-history-refusal-edit-line__driver', 'edit_line_test.go');
  const target = path.join(root, 'build', 'zzz_kogen_build_history_refusal_edit_line_acceptance_test.go');
  const overlayPath = path.join(tmpDir, 'overlay.json');
  fs.writeFileSync(overlayPath, JSON.stringify({ Replace: { [target]: driver } }));
  try {
    const out = execFileSync(
      'go',
      ['test', '-tags', 'kogen_edit_line_acceptance', `-overlay=${overlayPath}`, '-count=1', '-v', '-run', `^${testName}$`, './build'],
      { cwd: root, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] },
    );
    state.exit = 0;
    state.output = out;
  } catch (err) {
    state.exit = typeof err.status === 'number' ? err.status : 1;
    state.output = `${err.stdout || ''}${err.stderr || ''}`;
  }
  state.testName = testName;
}

When('kogen-build-history-refusal-edit-line: a Build changes two earlier Intent files', function () {
  runOverlayTest(this, 'TestKogenBuildHistoryRefusalEditLine_TwoFiles');
});

When('kogen-build-history-refusal-edit-line: a single write targets an earlier Intent file', function () {
  runOverlayTest(this, 'TestKogenBuildHistoryRefusalEditLine_SingleWrite');
});

When('kogen-build-history-refusal-edit-line: a Build carries edit lines for those two earlier Intent step files', function () {
  runOverlayTest(this, 'TestKogenBuildHistoryRefusalEditLine_AllowedEdits');
});

Then('kogen-build-history-refusal-edit-line: the refusal message holds both edit lines once each and still names retirement', function () {
  const state = getState(this);
  assert.equal(state.exit, 0, `expected ${state.testName} to pass, got exit ${state.exit}:\n${state.output}`);
  assert.ok(state.output.includes(`--- PASS: ${state.testName} `), `expected ${state.testName} to run and pass:\n${state.output}`);
});

Then('kogen-build-history-refusal-edit-line: the refusal message holds the edit line for that file and still names retirement', function () {
  const state = getState(this);
  assert.equal(state.exit, 0, `expected ${state.testName} to pass, got exit ${state.exit}:\n${state.output}`);
  assert.ok(state.output.includes(`--- PASS: ${state.testName} `), `expected ${state.testName} to run and pass:\n${state.output}`);
});

Then('kogen-build-history-refusal-edit-line: the Build edits both files without refusal', function () {
  const state = getState(this);
  assert.equal(state.exit, 0, `expected ${state.testName} to pass, got exit ${state.exit}:\n${state.output}`);
  assert.ok(state.output.includes(`--- PASS: ${state.testName} `), `expected ${state.testName} to run and pass:\n${state.output}`);
});

After(function () {
  const state = this[KEY];
  if (state && typeof state === 'object' && !Array.isArray(state) && typeof state.tmpDir === 'string') {
    fs.rmSync(state.tmpDir, { recursive: true, force: true });
    delete state.tmpDir;
  }
});
