const { When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const KEY = 'build-refuse-intent-history-edits';

function getState(world) {
  if (!world[KEY] || typeof world[KEY] !== 'object' || Array.isArray(world[KEY])) {
    world[KEY] = {};
  }
  return world[KEY];
}

function runOverlayTest(world, testName) {
  const state = getState(world);
  const root = process.cwd();
  const tmpDir = state.tmpDir || fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-hist-'));
  state.tmpDir = tmpDir;
  const driver = path.join(root, 'features', 'steps', 'build-refuse-intent-history-edits__driver', 'history_test.go');
  const target = path.join(root, 'build', 'zzz_build_refuse_intent_history_edits_acceptance_test.go');
  const overlayPath = path.join(tmpDir, 'overlay.json');
  fs.writeFileSync(overlayPath, JSON.stringify({ Replace: { [target]: driver } }));
  try {
    const out = execFileSync(
      'go',
      ['test', '-tags', 'kogen_history_acceptance', `-overlay=${overlayPath}`, '-count=1', '-v', '-run', `^${testName}$`, './build'],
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

When('build-refuse-intent-history-edits: I check refuseHistoricalWrite with AllowedProtected containing an earlier Intent file', function () {
  runOverlayTest(this, 'TestBuildRefuseIntentHistoryEdits_RefuseWrite');
});

When('build-refuse-intent-history-edits: I check historicalChanges with AllowedProtected containing an earlier Intent file', function () {
  runOverlayTest(this, 'TestBuildRefuseIntentHistoryEdits_HistoricalChanges');
});

When('build-refuse-intent-history-edits: I check allowsEdit for an earlier Intent file and a non-intent protected file', function () {
  runOverlayTest(this, 'TestBuildRefuseIntentHistoryEdits_AllowsEdit');
});

Then('build-refuse-intent-history-edits: the check passes', function () {
  const state = getState(this);
  assert.ok(state.testName, 'no check was run');
  const passLine = `--- PASS: ${state.testName} `;
  assert.equal(
    state.exit,
    0,
    `expected ${state.testName} in ./build to pass (exit 0), got exit ${state.exit}:\n${state.output}`,
  );
  assert.ok(
    state.output.includes(passLine),
    `expected ${state.testName} in ./build to actually run and pass (${passLine}), got:\n${state.output}`,
  );
});

After(function () {
  const state = this[KEY];
  if (state && typeof state === 'object' && !Array.isArray(state) && typeof state.tmpDir === 'string') {
    fs.rmSync(state.tmpDir, { recursive: true, force: true });
    delete state.tmpDir;
  }
});
