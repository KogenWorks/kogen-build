const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');
const { Given, Then, When } = require('@cucumber/cucumber');

const runFile = promisify(execFile);
const worldKey = 'build-allows-removing-old-intents';

Given('retiring-folders: an Intent that {string} the sentence that retires all earlier Intent folders', function (written) {
  this[worldKey] = { repository: 'with-folders', written };
});

Given('retiring-folders: a repository whose earlier Intent folders were removed', function () {
  this[worldKey] = { repository: 'folders-removed', written: 'lacks' };
});

When('retiring-folders: the builder {string}', { timeout: 300000 }, async function (action) {
  const state = this[worldKey];
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'kogen-retiring-folders-bin-'));
  try {
    const binary = path.join(dir, 'driver');
    await runFile('go', ['build', '-o', binary, './features/steps/build-allows-removing-old-intents__driver'], { timeout: 180000 });
    const { stdout } = await runFile(binary, [state.repository, state.written, action], { timeout: 180000, maxBuffer: 50 * 1024 * 1024 });
    state.report = JSON.parse(stdout);
  } finally {
    await fs.rm(dir, { recursive: true, force: true });
  }
});

Then('retiring-folders: the change is committed', function () {
  const { report } = this[worldKey];
  assert.equal(report.exit, 0, report.output);
  assert.equal(report.landed, true, report.output);
});

Then('retiring-folders: the change is committed without the earlier Intent folders', function () {
  const { report } = this[worldKey];
  assert.equal(report.exit, 0, report.output);
  assert.equal(report.landed, true, report.output);
  assert.deepEqual(report.files.filter((file) => file.startsWith('.kogen/intents/')), []);
  assert.ok(report.files.includes('features/steps/old-one__steps.js'), report.files.join(' '));
});

Then('retiring-folders: the builder was told it may delete files in earlier Intent folders', function () {
  const { report } = this[worldKey];
  assert.ok(report.builderInputs.includes("any tracked file in another Intent's folder under .kogen/intents may be deleted, never edited"), report.output);
});

Then('retiring-folders: the change ends with history_changed', function () {
  const { report } = this[worldKey];
  assert.equal(report.landed, false, report.output);
  assert.notEqual(report.exit, 0);
  assert.ok(report.output.includes('history_changed'), report.output);
});
