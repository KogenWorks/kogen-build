const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then, After, AfterAll} = require('@cucumber/cucumber');

const slug = 'failed-round-usage-reaches-totals';
const helper = `features/steps/${slug}__driver/fixture_test.go.txt`;
const test = 'TestAcceptanceFailedRoundUsage';
let dir = null;
let binary = null;
let script = null;
let run = null;

function compile() {
  if (binary) return;
  dir = fs.mkdtempSync(path.join(os.tmpdir(), 'failed-round-'));
  const overlay = path.join(dir, 'overlay.json');
  const out = path.join(dir, 'build.test');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {
    [path.resolve('build/failed_round_usage_acceptance_test.go')]: path.resolve(helper)
  }}));
  const args = ['test', '-c', '-trimpath', '-overlay', overlay, '-o', out, './build'];
  const built = spawnSync('go', args, {encoding: 'utf8', timeout: 110000});
  assert.equal(built.status, 0, `go ${args.join(' ')}: status=${built.status} ${built.error || ''}\n${built.stdout}\n${built.stderr}`);
  binary = out;
}

function count(text) {
  assert.match(text, /^[0-9.]+$/, `not a number in the scenario's table: ${text}`);
  return Number(text);
}

Given(`${slug}: a Build whose agent rounds are:`, {timeout: 115000}, function(table) {
  script = table.hashes().map(r => ({
    Does: r.round,
    Usage: r.input === '-' ? null : {Input: count(r.input), Cached: count(r.cached), Output: count(r.output), Cost: count(r.cost)}
  }));
  compile();
});

When(`${slug}: the Build has run, resumed after each usage limit`, {timeout: 100000}, function() {
  const file = path.join(dir, 'result.json');
  fs.rmSync(file, {force: true});
  const args = ['-test.run', `^${test}$`, '-test.count=1', '-test.timeout=80s'];
  const p = spawnSync(binary, args, {cwd: 'build', encoding: 'utf8', timeout: 90000,
    env: {...process.env, FAILED_ROUND_SCRIPT: JSON.stringify(script), FAILED_ROUND_RESULT: file}});
  const diag = `${test}: ${args.join(' ')}: status=${p.status} ${p.error || ''}\n${p.stdout}\n${p.stderr}`;
  assert.equal(p.status, 0, diag);
  assert.ok(fs.existsSync(file), `${diag}\n${test} was absent, skipped or wrote no result`);
  run = JSON.parse(fs.readFileSync(file, 'utf8'));
});

Then(`${slug}: the output has the line {string}`, function(line) {
  assert.ok(run.stdout.split('\n').includes(line), `want the line ${JSON.stringify(line)}, got:\n${run.stdout}`);
});

Then(`${slug}: the Build stops with {string}`, function(reason) {
  assert.equal(run.exit, 1, `got exit ${run.exit}, want 1:\n${run.stdout}`);
  assert.ok(run.stdout.split('\n').some(l => l.startsWith(`${reason}: `)), `want a stop with ${reason}, got:\n${run.stdout}`);
});

Then(`${slug}: the Build lands`, function() {
  assert.equal(run.exit, 0, `got exit ${run.exit}, want 0:\n${run.stdout}`);
  assert.equal(run.result.outcome, 'landed');
});

Then(`${slug}: executor.usage in result.json is exactly:`, function(text) {
  assert.deepEqual(run.result.executor.usage, JSON.parse(text));
});

Then(`${slug}: executor.rounds in result.json is {int}`, function(n) {
  assert.equal(run.result.executor.rounds, n);
});

After(function() {
  script = null;
  run = null;
});

AfterAll(function() {
  if (dir) fs.rmSync(dir, {recursive: true, force: true});
});
