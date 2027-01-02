const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { promisify } = require('node:util');
const { Given, Then, When } = require('@cucumber/cucumber');

const runFile = promisify(execFile);
const worldKey = 'build-lands-its-scenarios-in-spec';

Given('build-lands-its-scenarios-in-spec: a Build that {word} in a sample project', function (mode) {
  this[worldKey] = { mode };
});

When('build-lands-its-scenarios-in-spec: it runs', { timeout: 300000 }, async function () {
  const state = this[worldKey];
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'kogen-lands-spec-bin-'));
  try {
    const binary = path.join(dir, 'driver');
    await runFile('go', ['build', '-o', binary, './features/steps/build-lands-its-scenarios-in-spec__driver'], { timeout: 180000 });
    const { stdout } = await runFile(binary, [state.mode], { timeout: 180000, maxBuffer: 50 * 1024 * 1024 });
    state.report = JSON.parse(stdout);
  } finally {
    await fs.rm(dir, { recursive: true, force: true });
  }
});

Then('build-lands-its-scenarios-in-spec: it lands', function () {
  const { report } = this[worldKey];
  assert.equal(report.exit, 0, report.output);
  assert.equal(report.landed, true, report.output);
});

Then('build-lands-its-scenarios-in-spec: nothing is committed and {string} is named', function (file) {
  const { report } = this[worldKey];
  assert.equal(report.landed, false, report.output);
  assert.notEqual(report.exit, 0);
  assert.ok(report.builderInputs.includes(`no feature file in the repository uses: ${file}`), report.output);
});

Then('build-lands-its-scenarios-in-spec: the commit gives a project without spec\\/ the scenarios and no Intent folder', function () {
  const { report } = this[worldKey];
  assert.equal(report.specBefore, false);
  assert.ok(report.files.includes('spec/features/greeting.feature'), report.files.join(' '));
  assert.deepEqual(report.files.filter((file) => file.startsWith('.kogen/intents/')), []);
});

Then('build-lands-its-scenarios-in-spec: the project check passes in a fresh clone on the scenarios {string}', function (names) {
  const { report } = this[worldKey];
  assert.equal(report.cloneExit, 0, report.cloneCheck);
  assert.ok(report.cloneCheck.includes('1 passed'), report.cloneCheck);
  assert.deepEqual(report.scenarios, [names]);
});

Then('build-lands-its-scenarios-in-spec: no scenario is added and the result says {string}', function (reason) {
  const { report } = this[worldKey];
  assert.deepEqual(report.files.filter((file) => file.startsWith('spec/')), []);
  assert.ok(report.output.includes(`no observable change: ${reason}`), report.output);
  assert.equal(JSON.parse(report.result).no_scenario_reason, reason);
});
