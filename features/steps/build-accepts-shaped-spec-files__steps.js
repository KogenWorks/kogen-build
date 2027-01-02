'use strict';
const {Before, Given, When, Then} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const {spawn} = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const key = 'build-accepts-shaped-spec-files';
const testName = 'TestShapedSpecFilesAcceptance';

async function runDriver(plan) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'shaped-spec-'));
  try {
    const target = path.resolve('build/zz_shaped_spec_files_acceptance_test.go');
    assert.ok(!fs.existsSync(target), 'acceptance overlay target already exists: ' + target);
    const fixture = path.join(dir, 'fixture_test.go');
    fs.copyFileSync(path.join(__dirname, 'build-accepts-shaped-spec-files__driver/fixture.go.txt'), fixture);
    const overlay = path.join(dir, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[target]: fixture}}));
    const out = path.join(dir, 'out.json');
    const args = ['test', '-overlay', overlay, './build', '-run', '^' + testName + '$', '-count=1'];
    const child = spawn('go', args, {env: {...process.env, PWD: process.cwd(),
      SHAPED_SPEC_PLAN: JSON.stringify(plan), SHAPED_SPEC_OUT: out}});
    let output = '';
    child.stdout.on('data', (chunk) => { output += chunk; });
    child.stderr.on('data', (chunk) => { output += chunk; });
    const status = await new Promise((resolve, reject) => {
      child.on('error', reject);
      child.on('close', resolve);
    });
    assert.ok(status === 0 && fs.existsSync(out),
      `${testName} (go test ./build, mode ${plan.mode}) exit ${status}, result ${fs.existsSync(out) ? 'written' : 'absent: the test did not run to its end'}\n${output}`);
    return JSON.parse(fs.readFileSync(out, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

const paths = (table) => table.raw().map((row) => row[0]);
const landed = (run) => assert.equal(run.exit, 0, run.output);

Before(function () {
  this[key] = {mode: 'plain', new: [], existing: [], unnamed: [], later: [], after: []};
});

Given('build-accepts-shaped-spec-files: shaping wrote these new files for the approved Intent:', function (table) {
  this[key].new = paths(table);
});

Given('build-accepts-shaped-spec-files: shaping changed the committed file {string} for the approved Intent', function (file) {
  this[key].existing = [file];
});

Given('build-accepts-shaped-spec-files: the file {string} is uncommitted at approval and the Intent does not name it', function (file) {
  this[key].unnamed.push(file);
});

Given('build-accepts-shaped-spec-files: the committed file {string}, which the Intent names but shaping did not write, is changed after the approval', function (file) {
  this[key].later.push(file);
});

Given('build-accepts-shaped-spec-files: the file {string} appears after the approval', function (file) {
  this[key].after.push(file);
});

When('build-accepts-shaped-spec-files: the Intent is built', {timeout: 110000}, async function () {
  this[key].runs = await runDriver(this[key]);
});

When('build-accepts-shaped-spec-files: the Intent is built after its shaped files are edited', {timeout: 110000}, async function () {
  this[key].runs = await runDriver({...this[key], mode: 'edited'});
});

When('build-accepts-shaped-spec-files: the Intent is built after its shaped file is put back to the committed bytes', {timeout: 110000}, async function () {
  this[key].runs = await runDriver({...this[key], mode: 'reverted'});
});

When('build-accepts-shaped-spec-files: the Intent is built after its shaped files are edited and the checks run again without an approval', {timeout: 110000}, async function () {
  this[key].runs = await runDriver({...this[key], mode: 'renewed'});
});

Then('build-accepts-shaped-spec-files: the Build lands one commit that changes exactly:', function (table) {
  const run = this[key].runs[0];
  landed(run);
  assert.equal(run.commits, '1', run.output);
  assert.deepEqual([...run.committed].sort(), paths(table).sort());
  for (const file of run.committed) assert.equal(run.matches[file], true, file + ' is not committed with its shaped bytes');
});

Then('build-accepts-shaped-spec-files: the builder and the reviewer get these files as protected parts of the approved contract:', function (table) {
  const run = this[key].runs[0];
  for (const file of paths(table)) {
    assert.ok((run.builder || []).includes(file), 'builder protected paths lack ' + file + ': ' + run.builder);
    assert.ok((run.reviewer || []).includes(file), 'reviewer protected paths lack ' + file + ': ' + run.reviewer);
  }
});

Then('build-accepts-shaped-spec-files: an Intent without spec files is built as before', {timeout: 110000}, async function () {
  const [run] = await runDriver({mode: 'plain', new: [], existing: [], unnamed: [], later: [], after: []});
  landed(run);
  assert.deepEqual([...run.committed].sort(), ['app.txt', 'features/steps/integration_steps.js'], run.output);
});

Then('build-accepts-shaped-spec-files: the Build is refused as {string} with exit status {int} naming only these uncommitted files:', function (code, exit, table) {
  const run = this[key].runs[0];
  assert.equal(run.exit, exit, run.output);
  assert.ok(run.output.includes(code + ': '), run.output);
  const named = run.output.split('\n').filter((line) => /^ {2}spec\//.test(line)).map((line) => line.trim());
  assert.deepEqual(named.sort(), paths(table).sort(), run.output);
  assert.deepEqual([run.runs, run.requests, run.commits], [0, 0, '0'], run.output);
});

Then('build-accepts-shaped-spec-files: the Build is refused as {string} with exit status {int} naming {string} and {string}', function (code, exit, file, advice) {
  const run = this[key].runs[0];
  assert.equal(run.exit, exit, run.output);
  for (const part of [code + ': ', file, advice]) assert.ok(run.output.includes(part), `output lacks ${part}:\n${run.output}`);
  assert.deepEqual([run.runs, run.requests, run.commits], [0, 0, '0'], run.output);
});

Then('build-accepts-shaped-spec-files: after a new approval the Build lands and commits {string}', function (file) {
  const run = this[key].runs[1];
  landed(run);
  assert.ok(run.committed.includes(file) && run.matches[file], file + ' is not committed as approved: ' + run.output);
});
